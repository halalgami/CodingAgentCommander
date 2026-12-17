package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/hookmgr"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
	"github.com/halalgami/CodingAgentCommander/internal/ledger/live"
	"github.com/halalgami/CodingAgentCommander/internal/pricing"
	"github.com/halalgami/CodingAgentCommander/internal/sidebar"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
	"github.com/halalgami/CodingAgentCommander/internal/transcripts"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
)

// SessionInfo describes a launched session for the sidebar.
type SessionInfo struct {
	WindowID string `json:"windowID"`
	Name     string `json:"name"`
	Model    string `json:"model"`
	// Warning is set when a routed model's pre-launch check could not confirm
	// the model works but did not find it broken (see preflight).
	Warning string `json:"warning,omitempty"`
	// Profile is the capability profile of a routed session ("" for native).
	Profile string `json:"profile"`
}

// statEntry is a cached transcript parse. mod is the file's mtime when the
// parse was taken; prog is how far into the file that parse got.
//
// The mtime alone was the whole cache, and it could not hit for the sessions
// that matter: an ACTIVE session rewrites its transcript continuously, so the
// mtime differs on every 5s poll and a multi-MB file was re-parsed in full each
// tick. The cache worked only for sessions doing nothing. prog is what fixes
// that — transcripts are append-only, so a changed mtime means "read the tail",
// not "read it all again".
type statEntry struct {
	mod        int64
	prog       transcripts.Progress
	ctx, turns int
}

// sessionRec is the registry record for one launched session.
type sessionRec struct {
	Name, Cwd, Model, Provider              string
	LaunchedAt                              time.Time
	ClaudeSessionID, TranscriptPath, Status string
	RemoteControl                           bool
	// StatusSinceMs is the ms-epoch of the last Status TRANSITION, not the
	// session start: a session launched 61 minutes ago that has been idle for
	// 59 of them is not a marathon (§6.2). LastFinishMs and ErrorMs are
	// per-session, so a background session finishing cannot drag the selected
	// figure into "done" (§2.2 defect 10).
	StatusSinceMs int64
	LastFinishMs  int64
	ErrorMs       int64
	// AckMs is the ms-epoch the user last SELECTED (acknowledged) this
	// session. It is display-only and deliberately independent of Status: the
	// Stop hook fires on every assistant turn, so Status stays "finished" for
	// the rest of the process's life, and SelectSession must never rewrite it
	// (see its doc comment). legacyOverlayState instead compares AckMs against
	// LastFinishMs so looking at a finished session clears the overlay's
	// Awaiting reaction without touching session state — and a session that
	// finishes AGAIN after being acknowledged (bumping LastFinishMs past
	// AckMs) reasserts Awaiting rather than being muted forever.
	AckMs int64
	// AwaitingSession is non-empty while Claude Code shows a permission or
	// question prompt in this session (a Notification hook): it holds the
	// Claude session id that raised the prompt ("*" when the payload had none).
	// Only that session's UserPromptSubmit/PreToolUse/PostToolUse/Stop clear
	// it, so a sibling session in the same folder cannot clear it. Inserts are
	// refused while it is set: pasted text could land in the prompt's answer
	// UI. A relaunch or kill replaces/deletes the record, which clears it.
	AwaitingSession string
	// Profile is the capability profile a routed session runs with.
	Profile string
	// Tag is the random COMMANDER_TAG set in this window's environment at
	// launch; the http Stop hook echoes it so /stop can tell exactly which
	// window stopped. Empty for windows launched before this build.
	Tag string
	// PermMode is the permission_mode the session's hooks last reported
	// ("bypassPermissions" refuses room_wait, rooms spec §10.4).
	PermMode string
}

// SessionStats is the per-session card data.
type SessionStats struct {
	ContextTokens int `json:"contextTokens"`
	// ContextWindow is the model's input window, so the card can render
	// fullness ("45k / 1M") rather than a bare token count the user has no
	// scale for. Always nonzero — ContextWindow() substitutes a fallback.
	ContextWindow int    `json:"contextWindow"`
	Band          string `json:"band"`
	Turns         int    `json:"turns"`
	Model         string `json:"model"`
	Provider      string `json:"provider"`
	UptimeSeconds int    `json:"uptimeSeconds"`
	Status        string `json:"status"`
	RemoteControl bool   `json:"remoteControl"`
	Cwd           string `json:"cwd"`
	SessionID     string `json:"sessionID"`
	Title         string `json:"title"`
	Activity      string `json:"activity"`
	Tool          string `json:"tool"`
	Target        string `json:"target"`
	Summary       string `json:"summary"`
	ActivitySince int64  `json:"activitySince"`
	Unread        bool   `json:"unread"`
	// Hotspot: the current tool is working on a file flagged as a hotspot.
	Hotspot bool `json:"hotspot"`
	// AutoContinues counts auto-continue nudges on the current prompt.
	AutoContinues int `json:"autoContinues"`
	// Listening is the room thread a room_wait is open on (rooms §11).
	Listening string `json:"listening,omitempty"`
}

// adoptSurvivingWindows reconciles the windows surviving from a prior run, before
// the frontend's first ListSessions call. If
// tmux cannot be listed it does nothing: reconciling an empty list would prune
// every window's saved state, and the first successful poll adopts them.
func (a *App) adoptSurvivingWindows() {
	ws, err := a.host.List(a.cfg.TmuxSession)
	if err != nil {
		log.Printf("startup: not adopting windows: %v", err)
		return
	}
	a.reconcile(ws)
}

// startSession creates a session window for model m in folder, running claude
// with extraArgs (nil = fresh; []string{"--resume", id} = resume), records it in
// the registry, and sets a.current. Native vs routed env handled here.
func (a *App) startSession(folder string, m config.Model, extraArgs []string, profileID string) (SessionInfo, error) {
	// Backstop for every entry (launch, resume, swap, rooms).
	if err := refuseUnlaunchable(m); err != nil {
		return SessionInfo{}, err
	}
	if err := a.ensureLocal(m); err != nil {
		return SessionInfo{}, err
	}
	var env map[string]string
	var err error
	if m.IsRouted() {
		if ok, ref := modelReady(m); !ok {
			return SessionInfo{}, fmt.Errorf("model %q needs key: set %s in Providers", m.ID, ref)
		}
		if err = a.routerUp(); err != nil {
			return SessionInfo{}, err
		}
		env, err = launch.RoutedEnv(m, a.router.Port, a.masterKey)
	} else {
		env, err = launch.Env(m)
	}
	if err != nil {
		return SessionInfo{}, err
	}
	// Window name = project folder, so cards are tellable apart; the model
	// already shows on the card's badge (and via @commander_model for swap).
	name := filepath.Base(folder)
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = m.Label
		if name == "" {
			name = m.ID
		}
	}
	tag := randomHex(8)
	env[hookmgr.TagEnv] = tag
	if m.IsRouted() {
		if profileID == "" {
			profileID = a.LaunchProfile(folder, false)
		}
		env[launch.EnvCustomHeaders] = hookmgr.TagHeader + ": " + tag
	} else {
		profileID = ""
	}
	// Options first; anything after "--" (a first prompt) stays last.
	opts, rest := extraArgs, []string(nil)
	for i, x := range extraArgs {
		if x == "--" {
			opts, rest = extraArgs[:i], extraArgs[i:]
			break
		}
	}
	cmd := append(append([]string{}, launch.Command()...), opts...)
	// A folder with an open room: room tools (MCP) and the room brief (§10.1).
	if g := a.ra(); g != nil {
		if args, renv, ok := g.prepareLaunch(folder, tag); ok {
			cmd = append(cmd, args...)
			for k, v := range renv {
				env[k] = v
			}
		}
	}
	sid := resumeID(extraArgs)
	if sid == "" {
		sid = newSessionID()
		cmd = append(cmd, "--session-id", sid)
	}
	cmd = append(cmd, rest...)
	w, err := a.host.Launch(tmux.LaunchSpec{
		SessionName: a.cfg.TmuxSession, WindowName: name, Dir: folder, Env: env, Command: cmd,
		// Every variable Commander can set, not just this launch's: a native
		// launch sets only ANTHROPIC_MODEL, and would otherwise inherit the
		// proxy vars a routed launch left on the session.
		ClearEnv: append(launch.EnvKeys(), "MCP_TOOL_TIMEOUT"),
	})
	if err != nil {
		return SessionInfo{}, err
	}
	// A launch is authoritative for this window id, overwriting whatever an
	// earlier window with the same id left behind.
	if serr := a.windows.Set(w.ID, winstate.Record{Model: m.ID, SessionID: sid, Tag: tag, Profile: profileID, Provider: m.Provider}); serr != nil {
		a.reportError(fmt.Sprintf("could not record the model for %s: %v", name, serr))
	}
	a.mu.Lock()
	a.sessions[w.ID] = &sessionRec{
		Name: name, Cwd: folder, Model: m.ID, Provider: m.Provider, LaunchedAt: a.now(), Status: "active",
		StatusSinceMs: a.now().UnixMilli(), ClaudeSessionID: sid, Tag: tag, Profile: profileID,
	}
	a.current = w.ID
	a.mu.Unlock()
	if profileID != "" {
		a.registerCapSession(tag, profileID, m.ID)
		_ = a.upsertProject(folder, func(e *ProjectEntry) { e.LastProfile = profileID })
	}
	a.ledger.watch(folder, sid)
	return SessionInfo{WindowID: w.ID, Name: w.Name, Model: m.ID, Profile: profileID}, nil
}

// LaunchSession launches a session; remoteControl additionally enables Remote
// Control at claude startup (native Anthropic sessions only). profileID is
// the capability profile for a routed model ("" = the folder's, else the
// default); remember binds it to the folder. A routed model is probed first
// (preflight) unless skipCheck — the frontend's "Launch anyway".
func (a *App) LaunchSession(folder, modelID string, remoteControl bool, profileID string, remember, skipCheck bool) (SessionInfo, error) {
	return a.launchWith(folder, modelID, remoteControl, skipCheck, nil, profileID, remember)
}

// launchWith is LaunchSession with extra claude arguments in front (resume
// passes --resume <id>).
func (a *App) launchWith(folder, modelID string, remoteControl, skipCheck bool, extra []string, profileID string, remember bool) (SessionInfo, error) {
	m, ok := a.modelByID(modelID)
	if !ok {
		err := fmt.Errorf("unknown model %q", modelID)
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	if err := refuseUnlaunchable(m); err != nil {
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	if remoteControl {
		if m.IsRouted() {
			err := fmt.Errorf("remote control needs a native Anthropic session")
			a.reportError(err.Error())
			return SessionInfo{}, err
		}
		name := m.Label
		if name == "" {
			name = m.ID
		}
		extra = append(extra, "--remote-control", name)
	}
	// The profile's local image helper loads alongside the session model.
	if m.Provider == config.ProviderOllamaLocal {
		pid := profileID
		if pid == "" {
			pid = a.LaunchProfile(folder, false)
		}
		a.warmProfileHelper(m, pid)
	}
	warning, err := a.checkRouted(m, skipCheck)
	if err != nil {
		return SessionInfo{}, err
	}
	s, err := a.startSession(folder, m, extra, profileID)
	if err != nil {
		a.reportError(fmt.Sprintf("could not launch %s: %v", filepath.Base(folder), err))
		return s, err
	}
	s.Warning = warning
	if remember && s.Profile != "" {
		if err := a.setFolderProfile(folder, s.Profile); err != nil {
			a.reportError("Couldn't remember the profile for this folder: " + err.Error())
		}
	}
	if remoteControl {
		a.mu.Lock()
		if rec := a.sessions[s.WindowID]; rec != nil {
			rec.RemoteControl = true
		}
		a.mu.Unlock()
		_ = a.windows.Update(s.WindowID, func(r *winstate.Record) { r.RemoteControl = true })
	}
	// err is guaranteed nil here: the only earlier assignment to it returns
	// on failure above, so an `if err == nil` guard here would always be true.
	a.recordProjectOpen(folder, modelID) // remember this project for the history
	a.pushCompanion()                    // overlay reacts to a new running session
	return s, nil
}

// EnableRemoteControl types /remote-control into a native session so it can be
// continued from the Claude mobile app / claude.ai/code. If claude is mid-turn
// the command queues at the input line until the prompt returns — harmless.
// Routed sessions are rejected: Remote Control hard-fails when
// ANTHROPIC_BASE_URL is overridden to a proxy (claude-code v2.1.196+).
func (a *App) EnableRemoteControl(windowID string) error {
	a.mu.Lock()
	rec, ok := a.sessions[windowID]
	if !ok {
		a.mu.Unlock()
		return fmt.Errorf("unknown session %q", windowID)
	}
	provider, name := rec.Provider, rec.Name
	a.mu.Unlock()
	if provider != config.ProviderAnthropic {
		return fmt.Errorf("remote control needs a native Anthropic session (this one routes via %s)", provider)
	}
	if err := a.host.SendKeys(windowID, "/remote-control "+name); err != nil {
		return err
	}
	_ = a.windows.Update(windowID, func(r *winstate.Record) { r.RemoteControl = true })
	a.mu.Lock()
	rec.RemoteControl = true
	a.mu.Unlock()
	return nil
}

// ListSessions returns the live windows of the commander tmux session.
func (a *App) ListSessions() []SessionInfo {
	ws, err := a.host.List(a.cfg.TmuxSession)
	if err != nil {
		// Not "every window is gone": reconciling an empty list here would
		// prune winstate and wipe the user's sidebar arrangement on one
		// transient failure. Skip this tick and keep showing the last list;
		// the next poll retries.
		unreachable := errors.Is(err, tmux.ErrServerUnreachable)
		a.mu.Lock()
		last := append([]SessionInfo(nil), a.lastSessions...)
		first := unreachable && !a.tmuxDown
		if unreachable {
			a.tmuxDown = true
		}
		a.mu.Unlock()
		if first {
			a.reportError("Can't reach tmux: its server is still running but its socket was removed, and reconnecting failed. " +
				"Your sessions are still running; Commander keeps retrying.")
		}
		return last
	}
	a.reconcile(ws)
	var out []SessionInfo
	a.mu.Lock()
	for _, w := range ws {
		si := SessionInfo{WindowID: w.ID, Name: w.Name}
		if r := a.sessions[w.ID]; r != nil {
			si.Model, si.Profile = r.Model, r.Profile
		}
		out = append(out, si)
	}
	a.lastSessions, a.tmuxDown = out, false
	a.mu.Unlock()
	return out
}

// reconcile brings the in-memory registry in sync with the live tmux windows.
// The tmux `commander` session survives app restarts but the registry does not,
// so surviving windows would otherwise be unknown to SwapModel/SessionStats.
// For each window missing from the registry it creates a record, recovering the
// cwd from tmux and (best effort) the model from the window name (== model
// label at launch). Add-only: never prunes, to avoid racing a just-launched
// window that tmux hasn't listed yet.
func (a *App) reconcile(ws []tmux.WindowState) {
	// Forget windows that no longer exist. Ids are reused after a tmux server
	// restart, so without this a brand-new @1 could inherit a dead window's
	// model — and the file would grow for the life of the install.
	live := make([]string, 0, len(ws))
	for _, w := range ws {
		live = append(live, w.ID)
	}
	a.repairLostRecords(ws)
	if _, err := a.windows.Prune(live); err != nil {
		a.reportError(fmt.Sprintf("could not prune window state: %v", err))
	}
	lw := make([]sidebar.Window, 0, len(ws))
	for _, w := range ws {
		lw = append(lw, sidebar.Window{ID: w.ID, Cwd: w.Cwd})
	}
	if _, err := a.sidebar.Merge(lw); err != nil {
		a.reportError(fmt.Sprintf("could not save the sidebar layout: %v", err))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range ws {
		if _, ok := a.sessions[w.ID]; ok {
			continue
		}
		rec := &sessionRec{Name: w.Name, Cwd: w.Cwd, LaunchedAt: a.now(), Status: "active",
			StatusSinceMs: a.now().UnixMilli()}
		known, _ := a.windows.Get(w.ID)
		// Prefer what was recorded at launch; fall back to the window name
		// (== label at launch) for windows launched before this file existed.
		for _, m := range a.cfg.Models {
			if m.ID == known.Model || (known.Model == "" && (m.Label == w.Name || m.ID == w.Name)) {
				rec.Model = m.ID
				rec.Provider = m.Provider
				break
			}
		}
		rec.RemoteControl = known.RemoteControl
		rec.ClaudeSessionID = known.SessionID
		rec.Tag = known.Tag
		rec.Profile = known.Profile
		a.sessions[w.ID] = rec
		if known.SessionID != "" {
			a.ledger.watch(w.Cwd, known.SessionID)
		}
	}
}

// SelectSession changes which session the single pane shows.
//
// It deliberately does NOT touch the session's Status. Status is "active" from
// launch until the Stop hook — it means "not yet finished", not "doing
// something" — so writing "active" here silently un-finished any session the
// user clicked on, destroying the only record downstream consumers have
// (§2.2 defect 9). The deck already clears its own finished flag in
// stores.svelte.js select().
func (a *App) SelectSession(windowID string) error {
	a.mu.Lock()
	a.current = windowID
	sid := ""
	if r := a.sessions[windowID]; r != nil {
		r.AckMs = a.now().UnixMilli()
		sid = r.ClaudeSessionID
	}
	a.mu.Unlock()
	if sid != "" {
		a.ledger.tracker.Ack(sid, a.now().UnixMilli())
	}
	return nil
}

// KillSession terminates a session and forgets it.
func (a *App) KillSession(windowID string) error {
	if err := a.host.Kill(a.cfg.TmuxSession, windowID); err != nil {
		return err
	}
	a.mu.Lock()
	var cwd, sid, tag string
	if r := a.sessions[windowID]; r != nil {
		cwd, sid, tag = r.Cwd, r.ClaudeSessionID, r.Tag
	}
	a.dropAutoCont(windowID)
	delete(a.sessions, windowID)
	if a.current == windowID {
		a.current = ""
	}
	a.mu.Unlock()
	if sid != "" {
		a.ledger.unwatch(cwd, sid)
		a.ledger.tracker.Forget(sid) // gone now, not when it would have timed out
	}
	_ = a.windows.Delete(windowID)
	if tag != "" {
		a.unregisterCapSession(tag)
	}
	a.pushCompanion()
	return nil
}

// RenameSession renames a session's tmux window and registry name.
func (a *App) RenameSession(windowID, name string) error {
	if err := a.host.Rename(a.cfg.TmuxSession, windowID, name); err != nil {
		return err
	}
	a.mu.Lock()
	if r := a.sessions[windowID]; r != nil {
		r.Name = name
	}
	a.mu.Unlock()
	return nil
}

// SessionStats returns the card data for a session.
func (a *App) SessionStats(windowID string) SessionStats {
	a.mu.Lock()
	r := a.sessions[windowID]
	if r == nil {
		a.mu.Unlock()
		return SessionStats{}
	}
	model, provider, status := r.Model, r.Provider, r.Status
	cwd, tpath, launched := r.Cwd, r.TranscriptPath, r.LaunchedAt
	sid := r.ClaudeSessionID
	remoteControl := r.RemoteControl
	a.mu.Unlock()

	st := SessionStats{
		Model: model, Provider: provider, Status: status,
		UptimeSeconds: int(a.now().Sub(launched).Seconds()),
		RemoteControl: remoteControl,
		Cwd:           cwd,
	}
	st.SessionID = sid
	if sid != "" {
		st.AutoContinues = a.autocont.Count(sid)
	}
	if g := a.ra(); g != nil {
		st.Listening = g.listening(windowID)
	}
	var ls live.Session
	ok := false
	if sid != "" {
		ls, ok = a.ledger.tracker.Get(sid)
	}
	if ok {
		st.Title, st.Activity, st.Tool, st.Target = ls.Title, string(ls.State), ls.Tool, ls.Target
		st.Summary, st.ActivitySince, st.Unread = ls.Summary, ls.SinceMs, ls.Unread
		st.ContextTokens, st.Turns = int(ls.ContextTokens), int(ls.Messages)
		st.Hotspot = ls.State == live.Tool && a.ledger.isHotspot(cwd, ls.TargetPath)
	} else {
		if tpath == "" {
			if p, err := transcripts.NewestTranscript(a.projectsRoot(), cwd); err == nil {
				tpath = p
			}
		}
		if tpath != "" {
			st.ContextTokens, st.Turns = a.transcriptStats(tpath)
		}
	}
	if m, ok := a.modelByID(model); ok {
		// Every session bands by context fullness now. The dollar band it
		// replaced only ever applied to models carrying a rate, which in
		// practice meant the hand-written native Anthropic table — sessions
		// billed by subscription, where a per-turn figure was invented and
		// cost-red was noise.
		st.ContextWindow = m.ContextWindow()
		st.Band = pricing.ContextBand(st.ContextTokens, st.ContextWindow)
	}
	return st
}

// transcriptStats returns a transcript's context tokens and turn count.
//
// Unchanged mtime returns the cached numbers outright. A CHANGED mtime resumes
// from where the last parse stopped rather than starting over: the stats poll
// hits every session every 5s, and the sessions whose mtime keeps changing are
// exactly the ones the user is watching, so "re-parse on change" meant the
// active session paid full price forever. Measured on the largest transcript
// here, that is ~36ms/19MB per tick against ~23µs/456B.
//
// transcripts.Scan handles the case where resuming is unsafe (a file that
// shrank was rewritten, not appended to) by rescanning from zero.
func (a *App) transcriptStats(path string) (int, int) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0
	}
	mod := fi.ModTime().UnixNano()
	a.statMu.Lock()
	e, ok := a.statCache[path]
	a.statMu.Unlock()
	if ok && e.mod == mod {
		return e.ctx, e.turns
	}

	prev := transcripts.Progress{}
	if ok {
		prev = e.prog
	}
	// Never hold statMu across the read: this is file I/O on the poll path, and
	// a lock held across it would serialize every session behind the slowest.
	prog, err := transcripts.Scan(path, prev)
	if err != nil {
		return e.ctx, e.turns // keep the last good answer rather than showing zeros
	}
	a.statMu.Lock()
	if a.statCache == nil {
		a.statCache = map[string]statEntry{}
	}
	a.statCache[path] = statEntry{mod: mod, prog: prog, ctx: prog.Ctx, turns: prog.Turns}
	a.statMu.Unlock()
	return prog.Ctx, prog.Turns
}

// SwapModel changes a session's model in place: it kills the window and
// relaunches `claude --resume <id>` under the new model, same conversation.
// Everything that can fail (routed key, router startup) is checked BEFORE the
// old window is killed, so a failed swap never destroys the session.
func (a *App) SwapModel(windowID, newModelID string, skipCheck bool) (SessionInfo, error) {
	m, ok := a.modelByID(newModelID)
	if !ok {
		err := fmt.Errorf("unknown model %q", newModelID)
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	// Before anything is killed.
	if err := refuseUnlaunchable(m); err != nil {
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	if err := a.ensureLocal(m); err != nil {
		return SessionInfo{}, err
	}
	a.mu.Lock()
	old := a.sessions[windowID]
	if old == nil {
		a.mu.Unlock()
		return SessionInfo{}, fmt.Errorf("unknown session %q", windowID)
	}
	// Capture the fields while holding the lock; handleNotify writes this same
	// *sessionRec under a.mu, so reading them unlocked would be a data race.
	cwd, oldName, oldSID := old.Cwd, old.Name, old.ClaudeSessionID
	oldRC, oldTag, oldProfile := old.RemoteControl, old.Tag, old.Profile
	a.mu.Unlock()

	// Pre-flight (before killing): routed models need a key + a healthy router.
	if m.IsRouted() {
		if ok, ref := modelReady(m); !ok {
			err := fmt.Errorf("model %q needs key: set %s in Providers", m.ID, ref)
			a.reportError(err.Error())
			return SessionInfo{}, err
		}
		if err := a.routerUp(); err != nil {
			a.reportError(fmt.Sprintf("could not start the model router: %v", err))
			return SessionInfo{}, err
		}
	}
	warning, err := a.checkRouted(m, skipCheck)
	if err != nil {
		return SessionInfo{}, err
	}

	// Resolve the claude session id: registry, else newest transcript for cwd.
	// A registry id with no transcript means the session was launched with
	// --session-id but never prompted: there is nothing to resume.
	sid := oldSID
	neverPrompted := false
	if sid != "" {
		if _, err := os.Stat(a.ledger.transcriptPath(cwd, sid)); err != nil {
			sid, neverPrompted = "", true
		}
	}
	if sid == "" && !neverPrompted {
		if _, _, path, err := transcripts.StatsForCwd(a.projectsRoot(), cwd); err == nil {
			sid = strings.TrimSuffix(filepath.Base(path), ".jsonl")
		}
	}

	// Kill the old window and forget it.
	_ = a.host.Kill(a.cfg.TmuxSession, windowID)
	a.mu.Lock()
	a.dropAutoCont(windowID)
	delete(a.sessions, windowID)
	if a.current == windowID {
		a.current = ""
	}
	a.mu.Unlock()

	// Relaunch: resume the conversation if we have an id, else fresh.
	var extra []string
	if sid != "" {
		extra = []string{"--resume", sid}
	}
	// Carry Remote Control across the swap when the target is native; routed
	// targets can't bridge (RC refuses proxied BASE_URLs), so RC drops there.
	carryRC := oldRC && !m.IsRouted()
	if carryRC {
		name := oldName
		if name == "" {
			name = m.Label
		}
		extra = append(extra, "--remote-control", name)
	}
	a.unregisterCapSession(oldTag)
	info, err := a.startSession(cwd, m, extra, oldProfile)
	if err != nil {
		// The old window is already gone, but the conversation is safe on disk.
		werr := fmt.Errorf("swap relaunch failed (conversation preserved — relaunch %q to resume): %w", cwd, err)
		a.reportError(werr.Error())
		return SessionInfo{}, werr
	}
	// Preserve the user's display name.
	if oldName != "" {
		_ = a.host.Rename(a.cfg.TmuxSession, info.WindowID, oldName)
		a.mu.Lock()
		if r := a.sessions[info.WindowID]; r != nil {
			r.Name = oldName
		}
		a.mu.Unlock()
		info.Name = oldName
	}
	if carryRC {
		a.mu.Lock()
		if r := a.sessions[info.WindowID]; r != nil {
			r.RemoteControl = true
		}
		a.mu.Unlock()
		_ = a.windows.Update(info.WindowID, func(r *winstate.Record) { r.RemoteControl = true })
	}
	info.Warning = warning
	return info, nil
}

// configureHost gives the tmux host a file to remember its server in, beside
// windows.json, so a Commander started while the socket is missing can still
// reconnect (see internal/tmux/server.go).
func (a *App) configureHost() {
	if eh, ok := a.host.(*tmux.ExecHost); ok {
		eh.SetStateFile(filepath.Join(a.stateDir(), "tmux-server.json"))
	}
}

// windowOriginReader is implemented by hosts that can read a window's launch
// facts from its own process (tmux.ExecHost on macOS/Linux).
type windowOriginReader interface {
	WindowOrigin(windowID string) (tmux.Origin, bool)
}

// repairLostRecords re-identifies live windows that are new to the registry
// and have no saved record, from their own processes, and saves what it finds.
// The 2026-12-16 prune erased every record while the windows kept running;
// without this they come back with no session id (no transcript, no stats)
// and no tag (auto-continue cannot find them). Runs outside a.mu: it execs.
func (a *App) repairLostRecords(ws []tmux.WindowState) {
	or, ok := a.host.(windowOriginReader)
	if !ok {
		return
	}
	a.mu.Lock()
	var todo []string
	for _, w := range ws {
		if _, known := a.sessions[w.ID]; !known {
			todo = append(todo, w.ID)
		}
	}
	models := append([]config.Model(nil), a.cfg.Models...)
	a.mu.Unlock()
	for _, id := range todo {
		if r, ok := a.windows.Get(id); ok && (r.SessionID != "" || r.Tag != "") {
			continue // a saved record wins over what the process says
		}
		o, ok := or.WindowOrigin(id)
		if !ok {
			continue
		}
		_ = a.windows.Update(id, func(r *winstate.Record) {
			if r.SessionID != "" || r.Tag != "" {
				return // a launch saved its record while we read the pane
			}
			r.SessionID, r.Tag = o.SessionID, o.Tag
			for _, m := range models {
				if m.ID == o.Model {
					r.Model, r.Provider = m.ID, m.Provider
					break
				}
			}
		})
	}
}
