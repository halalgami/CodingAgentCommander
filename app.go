package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/halalgami/CodingAgentCommander/internal/anthropic"
	"github.com/halalgami/CodingAgentCommander/internal/attach"
	"github.com/halalgami/CodingAgentCommander/internal/autocont"
	"github.com/halalgami/CodingAgentCommander/internal/bedrock"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/deps"
	"github.com/halalgami/CodingAgentCommander/internal/hookmgr"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
	"github.com/halalgami/CodingAgentCommander/internal/ledger/live"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
	"github.com/halalgami/CodingAgentCommander/internal/pricing"
	"github.com/halalgami/CodingAgentCommander/internal/ptybridge"
	"github.com/halalgami/CodingAgentCommander/internal/quota"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/halalgami/CodingAgentCommander/internal/sidebar"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
	"github.com/halalgami/CodingAgentCommander/internal/transcripts"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
	"github.com/halalgami/CodingAgentCommander/internal/wsterm"
	"github.com/halalgami/CodingAgentCommander/internal/zen"
)

// ModelInfo is the picker entry sent to the frontend.
type ModelInfo struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Routed bool   `json:"routed"`
	Ready  bool   `json:"ready"`
	// Default marks config's default_model. Without it the picker preselected
	// the first catalog entry, so an upgraded config kept preselecting whatever
	// happened to be listed first — never the new models, which merge in at the
	// end.
	Default bool `json:"default"`
	// Provider is the catalog provider id ("anthropic", "ollama-cloud", …).
	// Present so the picker, the card swap and the palette can group by it —
	// they read Config(), not Models(), and ModelDetail's copy is unreachable
	// from there.
	Provider string `json:"provider"`
}

// SessionInfo describes a launched session for the sidebar.
type SessionInfo struct {
	WindowID string `json:"windowID"`
	Name     string `json:"name"`
	Model    string `json:"model"`
}

// BuildInfo is the app version/build stamp shown in the About panel. Values are
// injected at build time via ldflags (see Makefile); defaults are dev-run values.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"buildDate"`
}

// GetBuildInfo returns the ldflags-injected version stamp (main.appVersion etc.).
func (a *App) GetBuildInfo() BuildInfo {
	return BuildInfo{Version: appVersion, Commit: appCommit, BuildDate: appBuildDate}
}

// App is the Wails backend.
type App struct {
	ctx        context.Context
	cfg        config.Config
	host       tmux.Host
	wsPort     int
	wsListener net.Listener
	mu         sync.Mutex
	// current holds the session the single pane is showing.
	current string
	// sessions is the in-memory registry of launched sessions, keyed by
	// tmux window id. Guarded by mu.
	sessions map[string]*sessionRec
	// ledger owns the live session tracker, transcript ingest and (after
	// opt-in) the persistent project history.
	ledger   *ledgerSvc
	notifier Notifier
	emitter  Emitter
	quota    *quota.Sampler
	// masterKey is a random per-run secret used to authenticate to the local
	// LiteLLM proxy.
	masterKey string
	// wsToken is a random per-run secret gating the /ws terminal stream and the
	// /notify hook endpoint against other local processes / browser pages.
	wsToken string
	// configPath is where a.cfg was loaded from, and where mutations
	// (AddModel/RemoveModel) are persisted back to.
	configPath string
	// windows remembers each tmux window's model and Remote Control flag. This
	// was a pair of tmux user options until psmux turned out not to scope them
	// per window — see internal/winstate. Never nil: NewApp gives it a
	// memory-only store so a not-yet-started App is still usable.
	windows        *winstate.Store
	sidebar        *sidebar.Store
	stats          statsState                 // Al Asturlab (stats_bindings.go)
	ai             aiState                    // Al Asturlab AI features (asturlab_ai_bindings.go)
	dh             docHelperState             // documents library helper (dochelper_bindings.go)
	roomsSvc       roomsState                 // Commander rooms (rooms_bindings.go)
	roomStatus     atomic.Pointer[statusPump] // automatic room status (rooms_status.go)
	roomAgents     atomic.Pointer[roomAgents] // room MCP tools, inserts, listening (rooms_agent.go)
	roomsListenIPs []string                   // tests: 127.0.0.1
	roomsQueued    func() int                 // tests
	quitAnyway     atomic.Bool
	// autocont counts auto-continue nudges per Claude session; hookHTTP is
	// whether the installed Claude Code takes the http Stop hook (≥ 2.1.210).
	autocont *autocont.Tracker
	hookHTTP atomic.Bool

	// errors reported during startup wait for the frontend (TakeStartupErrors)
	errMu       sync.Mutex
	holdingErrs bool
	errsTaken   bool
	heldErrs    []string
	// router is the lazily-started local LiteLLM proxy used for routed
	// (non-anthropic) models. Guarded by routerMu.
	router   *router.Controller
	routerMu sync.Mutex
	// routerHash fingerprints the resolved config (yaml+env) the running proxy
	// was started with, so ensureRouter can detect drift (a model or key added
	// after start) and restart instead of serving a stale model list.
	routerHash string
	// runtimeInstalling guards against overlapping first-run LiteLLM installs
	// (a double-clicked Install button); a second call no-ops while one runs.
	runtimeInstalling atomic.Bool
	// discovering guards the Anthropic model-discovery pass. Only the drawer's
	// refresh button starts one now, but a double click must not merge twice
	// concurrently (that would race on a.cfg between read and persist).
	discovering atomic.Bool
	// pwshInstalling does the same for the on-demand PowerShell 7 download,
	// which matters more there: the archive is ~106 MB, so a double click would
	// otherwise mean downloading it twice into the same staging directory.
	pwshInstalling atomic.Bool
	// statCache memoizes parsed transcript stats keyed by path, invalidated by
	// mtime, so the 5s stats poll doesn't re-parse unchanged transcripts.
	statCache map[string]statEntry
	statMu    sync.Mutex
	// testCompanion, when non-nil, short-circuits companionSnapshot with a
	// fixed value so unit tests don't depend on live session/tmux state.
	testCompanion *CompanionState
	// finishSeq increments once per session finish (handleNotify); lastFinished
	// is that session's Name. Both feed companionState so the overlay can name
	// the just-finished session in a speech bubble. Guarded by mu.
	finishSeq    int
	lastFinished string
	// companion is the persisted desktop-companion configuration (enabled,
	// size, opacity, jiggle, model path). Guarded by companionMu.
	companion   CompanionConfig
	companionMu sync.Mutex
	// packPaths maps a media id to the absolute file path it serves, rebuilt
	// on every pack load. The media handler resolves ONLY through this map, so
	// a request path can never reach the filesystem. Guarded by packMu.
	packPaths map[string]string
	packMu    sync.Mutex
	// packGenPreviews is the same kind of map for a pack still being generated,
	// so the wizard can show art before it is saved. Kept separate from
	// packPaths, not merged into it, because LoadCompanionPack REPLACES
	// packPaths wholesale — merging would make previews vanish the moment
	// anything reloaded the live pack. Guarded by packMu, since both maps feed
	// the same handler.
	packGenPreviews map[string]string
	// packLibrary is the id map for THUMBNAILS of packs the user is browsing
	// but has not selected. Separate again, and for the same reason: packPaths
	// is replaced wholesale on every load, so the library's pictures would
	// vanish the moment any pack was chosen. Guarded by packMu.
	packLibrary map[string]string
	// loopPreviews serves the loop editor's current preview (one id at a
	// time). Separate for the same reason as packGenPreviews. Guarded by packMu.
	loopPreviews map[string]string
	// loopEdit is the loop editor's session, nil when it is closed. Guarded
	// by loopMu.
	loopEdit *loopEditSession
	loopMu   sync.Mutex
	// raidPaths maps a /media/raid/ id to the real file path it serves; rebuilt
	// on every raid pack load. raidDir is the active raid pack ("" = bundled).
	// Guarded by raidMu.
	raidPaths map[string]string
	raidDir   string
	raidMu    sync.Mutex
	// raidOpMu serialises whole raid pack operations (ensure → store → view):
	// Wails runs each bound call on its own goroutine (heroine packs review #4).
	raidOpMu sync.Mutex
	// attachMedia maps a confirmation thumbnail id to the symlink-resolved
	// image path it serves (/media/attach/<id>). Same shape and guarantees as
	// packPaths; ids are hashes, never paths. attachStore is the
	// pasted/captured-file folder, created lazily by attachments().
	attachMu    sync.Mutex
	attachMedia map[string]string
	attachStore *attach.Store
	// packGen is the single in-flight-or-unsaved generation run, and packGenMu
	// is the claim on that slot. A run holds the slot until its art is saved or
	// explicitly discarded: everything in a staging folder was paid for, so a
	// new run waits rather than clearing it. See packgen_run.go.
	packGen   *packGenRun
	packGenMu sync.Mutex
	// historyMu guards projects.json reads/writes (project-open history).
	historyMu sync.Mutex
	// freshInstall is true for the whole process's life iff config.toml did
	// not exist when startup() ran — see detectFreshInstall. Set once, before
	// any concurrent reader can exist, and read thereafter under mu inside
	// companionSnapshot alongside finishSeq/lastFinished.
	freshInstall bool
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

// Notifier shows a desktop notification.
type Notifier interface {
	Notify(title, body string) error
}

type osascriptNotifier struct{}

func (osascriptNotifier) Notify(title, body string) error {
	// macOS: one call does notification + sound.
	script := fmt.Sprintf(`display notification %q with title %q sound name "Ping"`, body, title)
	return exec.Command("osascript", "-e", script).Run()
}

// Emitter emits a frontend event.
type Emitter interface {
	Emit(event string, data ...any)
}

type wailsEmitter struct{ a *App }

func (w wailsEmitter) Emit(event string, data ...any) {
	if w.a.ctx != nil {
		wruntime.EventsEmit(w.a.ctx, event, data...)
	}
}

// hookPayload is the JSON Claude Code pipes to every hook (see
// hookmgr.Events). NotificationType and Message are set only for
// Notification.
type hookPayload struct {
	SessionID        string `json:"session_id"`
	Cwd              string `json:"cwd"`
	TranscriptPath   string `json:"transcript_path"`
	HookEventName    string `json:"hook_event_name"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
	// Stop-only fields (http Stop hook). LastAssistantMessage is a pointer:
	// absent (older Claude Code) must never be nudged.
	PromptID             string          `json:"prompt_id"`
	LastAssistantMessage *string         `json:"last_assistant_message"`
	PermissionMode       string          `json:"permission_mode"`
	BackgroundTasks      json.RawMessage `json:"background_tasks"`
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

// now is a tiny seam so tests don't depend on wall clock.
func (a *App) now() time.Time { return time.Now() }

// projectsRoot is ~/.claude/projects (overridable in tests).
func (a *App) projectsRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// NewApp constructs the backend.
func NewApp() *App {
	a := &App{host: tmux.NewExecHost(), sessions: map[string]*sessionRec{}, notifier: nativeNotifier{}, autocont: autocont.NewTracker(),
		windows: winstate.Open(""), sidebar: sidebar.Open("")}
	a.emitter = wailsEmitter{a: a}
	a.ledger = newLedgerSvc(a)
	a.raidDir = readRaidConfig()
	return a
}

// handleNotify processes one Claude Code hook payload. Every Commander hook
// posts here (hookmgr.Events) and hook_event_name says which fired. An empty
// name is a Stop: builds before the guard installed only the Stop hook, and a
// payload from one of those must keep meaning "finished".
func (a *App) handleNotify(body []byte) {
	var p hookPayload
	if json.Unmarshal(body, &p) != nil {
		return
	}
	a.learnSession(p)
	if p.PermissionMode != "" {
		a.mu.Lock()
		if m := a.matchRecs(p); len(m) == 1 {
			m[0].PermMode = p.PermissionMode
		}
		a.mu.Unlock()
	}
	switch p.HookEventName {
	case "", "Stop":
		a.setAwaiting(p, false)
		a.handleStop(p)
	case "Notification":
		if asksForAnswer(p) {
			a.setAwaiting(p, true)
		}
		// The dashboard ledger tracks every session, Commander's or not.
		a.ledger.hook(p.SessionID, p.NotificationType)
	case "UserPromptSubmit":
		a.setAwaiting(p, false)
		a.autocont.Reset(p.SessionID)
	case "PostToolUse":
		a.setAwaiting(p, false)
		a.autocont.Progress(p.SessionID)
	case "PreToolUse":
		a.setAwaiting(p, false)
	}
}

// asksForAnswer reports whether a Notification is a prompt the user must
// answer, as opposed to the 60s idle notice or an auth message.
func asksForAnswer(p hookPayload) bool {
	switch p.NotificationType {
	case "permission_prompt", "elicitation_dialog":
		return true
	case "":
		// Claude Code builds before notification_type existed: only the
		// message tells "Claude needs your permission to use Bash" from
		// "Claude is waiting for your input".
		return strings.Contains(strings.ToLower(p.Message), "permission")
	}
	return false
}

// matchRecs returns the Commander sessions a hook payload belongs to. Called
// with a.mu held. Hook payloads carry no window id, and their cwd is Claude
// Code's CURRENT directory (it moves when Claude cds), so: first the records
// whose ClaudeSessionID is the payload's, wherever they live; otherwise the
// records whose Cwd is the deepest ancestor-or-equal of the payload's cwd
// (path-component aware: /p/app does not contain /p/app2). More than one
// record back means the mapping is ambiguous.
func (a *App) matchRecs(p hookPayload) []*sessionRec {
	var out []*sessionRec
	if p.SessionID != "" {
		for _, r := range a.sessions {
			if r.ClaudeSessionID == p.SessionID {
				out = append(out, r)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	best := -1
	for _, r := range a.sessions {
		if !cwdContains(r.Cwd, p.Cwd) {
			continue
		}
		d := len(filepath.Clean(r.Cwd))
		switch {
		case d > best:
			best, out = d, []*sessionRec{r}
		case d == best:
			out = append(out, r)
		}
	}
	// A known session id that matched no record is a session nobody has
	// mapped yet: only records without an id are candidates, so a session
	// launched with --session-id is never finished by someone else's Stop.
	if p.SessionID != "" && len(out) > 1 {
		var unmapped []*sessionRec
		for _, r := range out {
			if r.ClaudeSessionID == "" {
				unmapped = append(unmapped, r)
			}
		}
		if len(unmapped) > 0 {
			return unmapped
		}
	}
	return out
}

// cwdContains reports whether root is cwd or one of its ancestors. An empty
// root only matches an empty cwd (tests, and sessions with no folder).
func cwdContains(root, cwd string) bool {
	if root == "" || cwd == "" {
		return root == cwd
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(cwd))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// learnSession records the Claude session id on the record when the payload
// identifies it unambiguously (exactly one candidate and none already mapped
// to this id).
func (a *App) learnSession(p hookPayload) {
	if p.SessionID == "" {
		return
	}
	a.mu.Lock()
	var id, oldSID, cwd string
	if m := a.matchRecs(p); len(m) == 1 && m[0].ClaudeSessionID != p.SessionID {
		oldSID, cwd = m[0].ClaudeSessionID, m[0].Cwd
		m[0].ClaudeSessionID = p.SessionID
		for wid, r := range a.sessions {
			if r == m[0] {
				id = wid
			}
		}
	}
	a.mu.Unlock()
	if id == "" {
		return
	}
	// First id seen for an old session, or a new one adopted after /clear:
	// remember it across restarts and follow its transcript instead.
	_ = a.windows.Update(id, func(r *winstate.Record) { r.SessionID = p.SessionID })
	if oldSID != "" {
		a.ledger.unwatch(cwd, oldSID)
	}
	a.ledger.watch(cwd, p.SessionID)
}

// awaitingKey is the value AwaitingSession holds for payload p.
func awaitingKey(p hookPayload) string {
	if p.SessionID == "" {
		return "*"
	}
	return p.SessionID
}

// setAwaiting raises or clears the guard. Raising marks every record matchRecs
// returns: the mapped session, or — mapping unknown — every candidate, because
// refusing an insert into the wrong session is the safe direction to be wrong
// in. Clearing touches only records whose AwaitingSession is this payload's id
// (for the id-less "*" key, only the payload's candidates), so a sibling
// session in the same folder cannot clear another's prompt.
func (a *App) setAwaiting(p hookPayload, raise bool) {
	key := awaitingKey(p)
	a.mu.Lock()
	defer a.mu.Unlock()
	matched := a.matchRecs(p)
	if raise {
		for _, r := range matched {
			r.AwaitingSession = key
		}
		return
	}
	for _, r := range a.sessions {
		if r.AwaitingSession != key {
			continue
		}
		if key == "*" && !slices.Contains(matched, r) {
			continue
		}
		r.AwaitingSession = ""
	}
}

// handleStop processes a Stop-hook payload: update the matching session and,
// if it isn't the focused pane, desktop-notify + emit the finished event.
func (a *App) handleStop(p hookPayload) {
	a.mu.Lock()
	var id string
	var rec *sessionRec
	// Finish the session the payload belongs to; with several candidates and
	// no mapping it is ambiguous, and guessing would finish (and re-map) the
	// wrong one, so skip. A lone candidate is learned by learnSession.
	if m := a.matchRecs(p); len(m) == 1 {
		rec = m[0]
		for wid, r := range a.sessions {
			if r == rec {
				id = wid
			}
		}
	}
	if rec == nil {
		a.mu.Unlock()
		return // not a Commander session, or ambiguous
	}
	if p.TranscriptPath != "" {
		rec.TranscriptPath = p.TranscriptPath
	}
	rec.Status = "finished"
	nowMs := a.now().UnixMilli()
	rec.StatusSinceMs = nowMs
	rec.LastFinishMs = nowMs
	a.finishSeq++
	a.lastFinished = rec.Name
	focused := a.current == id
	name := rec.Name
	a.mu.Unlock()

	a.ledger.hook(p.SessionID, string(live.HookStop))
	if pp := a.pump(); pp != nil {
		last := ""
		if p.LastAssistantMessage != nil {
			last = *p.LastAssistantMessage
		}
		a.mu.Lock()
		w := winInfoOf(id, rec)
		a.mu.Unlock()
		go pp.finished(w, last)
	}
	if g := a.ra(); g != nil {
		go g.flush(id)
	}
	a.emitter.Emit("session:finished", id)
	if !focused {
		_ = a.notifier.Notify("Commander", "Claude finished in "+name)
	}
	a.pushCompanion() // overlay reacts (wave) to the finish
}

// settingsPath is ~/.claude/settings.json, where Claude Code hooks live.
func (a *App) settingsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

type shutdownStep struct {
	name string
	fn   func()
}

// shutdownSteps lists the quit work in order. Rooms (the libp2p host and its
// mDNS server) is the step most likely to block, so it runs LAST: when the
// watchdog cuts a hang short, the ledger has flushed, Commander's Stop hook is
// out of ~/.claude/settings.json and the router is down.
func (a *App) shutdownSteps() []shutdownStep {
	return []shutdownStep{
		{"overlay", overlayCloseFn},
		{"ledger", a.ledger.stop},
		{"stop hook", func() { _ = hookmgr.Remove(a.settingsPath()) }},
		{"local listener", func() {
			if a.wsListener != nil {
				_ = a.wsListener.Close() // stop the local http server (was leaked before)
			}
		}},
		{"router", func() {
			if a.router != nil {
				_ = a.router.Stop()
			}
			// Belt-and-suspenders: reap any litellm worker Stop() may have missed, then
			// remove the generated yaml + hook (regenerated fresh on next launch).
			router.ReapStale(a.litellmConfigPath())
			a.removeRouterFiles()
		}},
		{"ai calls", a.aiCancelAll}, // Asturlab + doc helper; cancel only, never waits
		{"rooms", a.closeRooms},
	}
}

// shutdownStepOrder is the step names, for the ordering test.
func shutdownStepOrder() []string {
	var a App
	var out []string
	for _, st := range a.shutdownSteps() {
		out = append(out, st.name)
	}
	return out
}

// shutdown is the Wails OnShutdown hook: remove Commander's Stop hook, stop the
// router, and clean up the generated router files so nothing lingers on disk.
//
// Every step runs under a watchdog (shutdown_watchdog.go): each is timed into
// ~/.local/state/commander/shutdown.log, and if the whole hook runs past
// shutdownTimeout the goroutines are dumped there and the process exits rather
// than freezing into a Force Quit.
func (a *App) shutdown(ctx context.Context) {
	w, closeLog := openShutdownLog()
	defer closeLog()
	tr := newShutdownTrace(w, shutdownTimeout, func() { os.Exit(0) })
	runShutdown(tr, a.shutdownSteps(), tmuxState, tmuxStateGrace)
}

// tmuxStateGrace is how long a quit waits, after its steps, for the tmux state
// line still being read.
const tmuxStateGrace = 500 * time.Millisecond

// runShutdown runs the steps under tr. The tmux state is read concurrently and
// logged as soon as it arrives: read first and inline, its two 2 s tmux calls
// could spend the whole watchdog budget on a hung tmux server, and the watchdog
// would then exit before the ledger flushed or the Stop hook came out.
func runShutdown(tr *shutdownTrace, steps []shutdownStep, state func() string, grace time.Duration) {
	logged := make(chan struct{})
	go func() {
		tr.logf("%s", state())
		close(logged)
	}()
	for _, st := range steps {
		tr.step(st.name, st.fn)
	}
	select {
	case <-logged:
	case <-time.After(grace):
		tr.logf("tmux: state not read within %s", grace)
	}
	tr.done()
}

// removeRouterFiles deletes the generated LiteLLM config and its callback hook.
func (a *App) removeRouterFiles() {
	p := a.litellmConfigPath()
	_ = os.Remove(p)
	_ = os.Remove(filepath.Join(filepath.Dir(p), router.HookFile))
}

func configPath() string {
	if p := os.Getenv("COMMANDER_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "commander", "config.toml")
}

// detectFreshInstall reports whether path did not exist at the moment of the
// call — the signal for "this is the very first run". It must be checked
// BEFORE loadConfigFrom, which creates a default config.toml as a side
// effect of the file being missing (see loadConfigFrom's doc comment); calling
// it after would always observe the file loadConfigFrom just wrote and report
// false. A pure path->bool function so the "once, then never again for this
// path" property is unit-testable without going through startup()'s network
// and tmux side effects.
func detectFreshInstall(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

// loadConfigFrom loads the catalog. A missing file is first-run, not an
// error: Commander seeds the native-Anthropic starter catalog and writes it,
// so a fresh install boots launchable with zero setup (subscription users
// need no keys). Any other load error (bad TOML, empty catalog) still fails.
func (a *App) loadConfigFrom(path string) error {
	c, err := config.Load(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		c = config.Default()
		if serr := config.Save(path, c); serr != nil {
			return serr
		}
	}
	a.cfg = c
	a.configPath = path
	return nil
}

// reportError surfaces a non-fatal failure to the user as a toast.
//
// Commander is a GUI binary with no console attached, so log output goes
// nowhere anyone will read: a catalog merge that failed to persist looked
// exactly like one that worked, and the picker just stayed stale. Emitting
// means the one person who can act on it finds out.
//
// Safe before startup and in tests, where there is no context to emit on:
// wailsEmitter.Emit is already nil-ctx guarded (app.go:169-173), and routing
// through the seam makes the failure paths assertable.
func (a *App) reportError(msg string) {
	a.errMu.Lock()
	if a.holdingErrs {
		a.heldErrs = append(a.heldErrs, msg)
		a.errMu.Unlock()
		return
	}
	a.errMu.Unlock()
	if a.emitter == nil {
		return
	}
	a.emitter.Emit("app:error", msg)
}

// holdStartupErrors keeps errors reported during startup (before the frontend
// listens, when an emitted toast would be lost) until TakeStartupErrors.
//
// A no-op once the frontend has taken them: on darwin OnStartup runs in a
// goroutine while the page loads, and a hold started after the take would
// never be released. A safety release after 20 s covers a frontend that never asks.
func (a *App) holdStartupErrors() {
	a.errMu.Lock()
	if !a.errsTaken {
		a.holdingErrs = true
	}
	a.errMu.Unlock()
	time.AfterFunc(20*time.Second, func() {
		for _, m := range a.TakeStartupErrors() {
			a.reportError(m)
		}
	})
}

// TakeStartupErrors returns the errors held since startup and lets later ones
// through as app:error events. The frontend calls it once it is listening.
func (a *App) TakeStartupErrors() []string {
	a.errMu.Lock()
	defer a.errMu.Unlock()
	out := a.heldErrs
	a.heldErrs, a.holdingErrs, a.errsTaken = nil, false, true
	if out == nil {
		out = []string{}
	}
	return out
}

// startup is the Wails OnStartup hook: load config and start the ws server.
func (a *App) startup(ctx context.Context) {
	a.holdStartupErrors()
	a.ctx = ctx
	// Finder/Dock launches inherit launchd's minimal PATH; make homebrew,
	// pip-user, and /etc/paths.d locations visible so tmux/claude/litellm
	// resolve the same as from a terminal.
	launch.AugmentPATH()
	// After AugmentPATH so a Finder launch finds tmux. Off the startup path:
	// a wedged tmux must not delay the window.
	go logLaunch()
	// Must run before loadConfigFrom, which creates config.toml when absent.
	a.mu.Lock()
	a.freshInstall = detectFreshInstall(configPath())
	a.mu.Unlock()
	if err := a.loadConfigFrom(configPath()); err != nil {
		// Surface via an empty picker; the UI shows a config hint.
		return
	}
	a.refreshAnthropicModels()
	// No live discovery here or on a timer (owner, 2026-11-15: no unnecessary
	// calls with the Claude login). Anthropic is asked for new models only when
	// the user presses Refresh in the Models drawer (RefreshModels); the
	// built-in catalog above covers every model known at build time.
	a.masterKey = randomHex(24)
	a.wsToken = randomHex(24)
	// Reap any litellm orphaned by a prior unclean exit before starting fresh.
	router.ReapStale(a.litellmConfigPath())
	a.router = router.NewController(0)
	a.startWS()
	// Pasted/captured attachments older than a week are this app's to delete;
	// dropped files were never copied and are untouched.
	go func() { _, _ = a.attachments().Reap(7 * 24 * time.Hour) }()
	a.setHookHTTP(autocont.HookReady(deps.ClaudeVersion()))
	if err := hookmgr.Install(a.settingsPath(), a.wsPort, a.wsToken, a.hookHTTP.Load()); err != nil {
		// The toast is likely lost: startup runs before the frontend subscribes.
		log.Printf("hookmgr: %v", err)
		var se *hookmgr.SkippedError
		if errors.As(err, &se) {
			a.reportError(fmt.Sprintf("Couldn't install Commander's Claude Code hooks for: %s — ~/.claude/settings.json has an unexpected shape there", strings.Join(se.Events, ", ")))
		} else {
			a.reportError(fmt.Sprintf("Couldn't install Commander's Claude Code hooks: %v", err))
		}
	}
	a.ledger.start(a.ctx)
	a.startQuota(a.ctx)
	if err := a.openRooms(); err != nil {
		a.reportError("Rooms could not start: " + err.Error())
	}
	a.windows = winstate.Open(a.winStatePath())
	a.sidebar = sidebar.Open(a.sidebarPath())
	a.reconcile(a.reconcileWindows()) // adopt any windows surviving from a prior run
	a.initCompanion()                 // load config, reconcile the overlay with its kind, push state
}

// refreshAnthropicModels keeps the native side of the catalog current.
//
// Two passes, for two different kinds of staleness. The built-in catalog merges
// synchronously — no network — so the picker is right before the frontend's
// first Config() call, and an install carrying a config written by an older
// build picks up this release's models without hand-editing TOML. Models
// released since the build are found only when the user presses Refresh in the
// Models drawer (RefreshModels → runDiscovery), never at startup.
//
// Add-only in both passes: a model the user renamed or repriced keeps their
// edits, and only ids absent from the catalog are appended. Deletions survive
// too — the built-in pass is gated on anthropic.CatalogRev, so a model removed
// on purpose only comes back after an upgrade that changed the list. Live
// discovery has no such gate: it cannot tell "released since the build" from
// "deleted by the user", and re-adding is the less surprising of the two.
func (a *App) refreshAnthropicModels() {
	a.mu.Lock()
	stale := a.cfg.AnthropicCatalogRev < anthropic.CatalogRev
	a.mu.Unlock()
	if stale {
		if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
			// Not worth failing launch over — the picker still shows whatever
			// the config already had — but the user has to be told, or a stale
			// picker is indistinguishable from a current one.
			a.reportError(fmt.Sprintf("model catalog could not be updated: %v", err))
		}
	}
}

// anthropicCredential resolves something to authenticate discovery with.
//
// An exported ANTHROPIC_API_KEY wins, matching the SDKs' own precedence and
// letting anyone who wants a specific key force it. Otherwise it falls back to
// the Claude Code OAuth login — the same keychain item the usage drawer reads,
// which is what a subscription-only install actually has. Discovery used to
// require the key and nothing else, which meant it silently never ran for the
// native users it was written for.
func (a *App) anthropicCredential() anthropic.Credential {
	if key := os.Getenv(anthropic.KeyEnv); key != "" {
		return anthropic.Credential{Token: key}
	}
	// Deliberately not cached. The CLI refreshes this token in place, and a
	// cached copy would outlive the refresh and start 401ing; re-reading the
	// keychain once a day costs nothing.
	if tok, err := oauthTokenFn(); err == nil {
		return anthropic.Credential{Token: tok, OAuth: true}
	}
	return anthropic.Credential{}
}

// RefreshModels runs discovery now and reports the outcome to the caller.
// Bound for the models drawer's refresh button, which needs the error in hand
// rather than fired off as a toast.
func (a *App) RefreshModels() error {
	return a.runDiscovery()
}

// runDiscovery merges any models the available credential can see that the
// catalog does not already carry.
//
// Add-only, and the revision is left alone: discovery is not the built-in
// catalog, and stamping CatalogRev here would suppress the next build's merge.
func (a *App) runDiscovery() error {
	// A pass already running is not a failure — the caller gets the result of
	// that one a moment later, via models:updated.
	if !a.discovering.CompareAndSwap(false, true) {
		return nil
	}
	defer a.discovering.Store(false)

	cred := a.anthropicCredential()
	if cred.Empty() {
		return fmt.Errorf("no Anthropic credential: sign in with `claude` once, or export %s", anthropic.KeyEnv)
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	found, err := anthropic.ListModels(ctx, cred)
	if err != nil {
		return fmt.Errorf("could not check Anthropic for new models: %w", err)
	}
	models := make([]config.Model, 0, len(found))
	for _, m := range found {
		models = append(models, config.Model{
			ID: m.ID, Label: m.Label, Provider: config.ProviderAnthropic,
			MaxInputTokens: m.MaxInputTokens, MaxOutputTokens: m.MaxOutputTokens,
		})
	}
	if err := a.mergeAnthropic(models, 0); err != nil {
		return fmt.Errorf("discovered models could not be saved: %w", err)
	}
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "models:updated")
	}
	return nil
}

// mergeAnthropic appends the models whose ids are not already in the catalog and
// persists before committing, matching every other catalog mutation. A rev of 0
// leaves AnthropicCatalogRev alone. Returns nil when there is nothing to do.
//
// Add-only for everything the user can edit — a renamed model keeps its name —
// with one exception: an entry carrying no token limits is backfilled from the
// incoming one. Those limits are new, so a config written by any earlier build
// has none, and add-only alone would mean every pre-existing model banded
// against the fallback window forever. Backfilling only the zero case cannot
// clobber a user's choice, because there was no field to choose.
func (a *App) mergeAnthropic(models []config.Model, rev int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := make(map[string]int, len(a.cfg.Models))
	for i, m := range a.cfg.Models {
		at[m.ID] = i
	}
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	added, filled := 0, 0
	for _, m := range models {
		i, ok := at[m.ID]
		if !ok {
			at[m.ID] = len(next.Models)
			next.Models = append(next.Models, m)
			added++
			continue
		}
		if next.Models[i].MaxInputTokens == 0 && m.MaxInputTokens > 0 {
			next.Models[i].MaxInputTokens = m.MaxInputTokens
			next.Models[i].MaxOutputTokens = m.MaxOutputTokens
			filled++
		}
	}
	if rev > next.AnthropicCatalogRev {
		next.AnthropicCatalogRev = rev
	} else if added == 0 && filled == 0 {
		return nil
	}
	if a.configPath == "" {
		return nil // no config on disk yet (tests)
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next // commit only after successful persist
	return nil
}

// reconcileWindows lists the live tmux windows (helper so startup reconciles
// before the frontend's first ListSessions call).
func (a *App) reconcileWindows() []tmux.WindowState {
	ws, _ := a.host.List(a.cfg.TmuxSession)
	return ws
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// routerConfigAndEnv builds the LiteLLM config for the catalog's routed models
// and resolves each model's key_env from the keychain. Returns the yaml, the
// KEY_ENV=value env entries for the proxy process, and the list of key_envs
// that have no stored key (missing).
func (a *App) routerConfigAndEnv() ([]byte, []string, []string, error) {
	models := a.snapshotModels()
	seen := map[string]bool{}
	keyOK := map[string]bool{}
	var env, missing []string
	// inject resolves ref from the keychain (once) into the proxy env; returns
	// whether the key is present. Safe to call repeatedly for the same ref.
	inject := func(ref string) bool {
		if !seen[ref] {
			seen[ref] = true
			if val, gerr := secrets.Get(ref); gerr == nil && val != "" {
				keyOK[ref] = true
				env = append(env, ref+"="+val)
			}
		}
		return keyOK[ref]
	}
	for _, m := range models {
		if !m.IsRouted() {
			continue
		}
		for _, ref := range m.CredEnvs() { // required
			if !inject(ref) && !contains(missing, ref) {
				missing = append(missing, ref)
			}
		}
		for _, ref := range m.OptionalCredEnvs() { // best-effort, never "missing"
			inject(ref)
		}
	}
	var ready []config.Model
	for _, m := range models {
		if m.IsRouted() && credsPresent(m, keyOK) {
			ready = append(ready, m)
		}
	}
	opts := router.Options{AWSSessionToken: keyOK[config.AWSSessionTokenEnv]}
	env = append(env, router.ModelInfoEnv(ready)...)
	if skip := router.ThinkingSkipIDs(ready); len(skip) > 0 {
		env = append(env, router.SkipThinkingEnv+"="+strings.Join(skip, ","))
	}
	yaml, err := router.GenerateConfig(ready, a.masterKey, opts)
	if err != nil {
		return nil, nil, nil, err
	}
	return yaml, env, missing, nil
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// credsPresent reports whether every keychain ref the model needs is in have.
func credsPresent(m config.Model, have map[string]bool) bool {
	for _, ref := range m.CredEnvs() {
		if !have[ref] {
			return false
		}
	}
	return true
}

// credOK reports whether one keychain ref is set, memoizing into cache.
//
// go-keyring's darwin backend SPAWNS /usr/bin/security for every read (~10ms).
// Models share refs heavily — a dozen Zen models all name ZEN_KEY — so without
// a cache a single sweep pays that per model rather than per credential, and on
// a locked keychain each spawn can prompt.
func credOK(ref string, cache map[string]bool) bool {
	if v, ok := cache[ref]; ok {
		return v
	}
	v, err := secrets.Get(ref)
	ok := err == nil && v != ""
	cache[ref] = ok
	return ok
}

// modelReadyWith is modelReady over a shared lookup cache, for callers checking
// many models at once. The cache is per-sweep, never long-lived: a stale answer
// here would claim a model is ready after its key was deleted.
func modelReadyWith(m config.Model, cache map[string]bool) (bool, string) {
	for _, ref := range m.CredEnvs() {
		if !credOK(ref, cache) {
			return false, ref
		}
	}
	return true, ""
}

// modelReady reports whether every credential the model needs is in the
// keychain; on the first missing one it returns that ref for the error message.
func modelReady(m config.Model) (bool, string) {
	return modelReadyWith(m, map[string]bool{})
}

// LitellmRuntimeStatus reports whether the LiteLLM proxy runtime is resolvable
// (system pip install or the app-managed venv) and, if not, whether a first-run
// install can build it here. The frontend calls this to decide whether to prompt.
func (a *App) LitellmRuntimeStatus() router.RuntimeStatus { return router.Status() }

// InstallLitellmRuntime builds the managed LiteLLM runtime in the background,
// streaming progress to the frontend via events:
//
//	litellm-install:log    string  — one line of venv/pip output
//	litellm-install:done   (none)  — install succeeded
//	litellm-install:error  string  — install failed, with the message
//
// It returns immediately; the frontend listens for the terminal event. A second
// call while an install is in flight is a no-op.
func (a *App) InstallLitellmRuntime() {
	if !a.runtimeInstalling.CompareAndSwap(false, true) {
		return // an install is already running
	}
	go func() {
		defer a.runtimeInstalling.Store(false)
		emit := func(line string) { wruntime.EventsEmit(a.ctx, "litellm-install:log", line) }
		if err := router.InstallRuntime(a.ctx, "", emit); err != nil {
			wruntime.EventsEmit(a.ctx, "litellm-install:error", err.Error())
			return
		}
		wruntime.EventsEmit(a.ctx, "litellm-install:done")
	}()
}

// DependencyStatus reports every external tool Commander needs — tmux (psmux on
// Windows), pwsh 7 there too, and the claude CLI — with the resolved path and an
// install hint for the ones that are missing.
//
// The frontend calls this on startup so a missing dependency surfaces as a named
// prompt rather than as `exec: "tmux": executable file not found in %PATH%` on
// the first launch attempt.
func (a *App) DependencyStatus() []deps.Tool { return deps.Status() }

// InstallPwsh downloads the pinned PowerShell 7 into the managed runtime dir in
// the background, streaming progress to the frontend via events:
//
//	pwsh-install:log    string  — one line of download/extract progress
//	pwsh-install:done   (none)  — install succeeded
//	pwsh-install:error  string  — install failed, with the message
//
// It returns immediately; the frontend listens for the terminal event. A second
// call while an install is in flight is a no-op. Windows-only in practice — off
// Windows deps.InstallPwsh reports that pwsh is not required.
func (a *App) InstallPwsh() {
	if !a.pwshInstalling.CompareAndSwap(false, true) {
		return // an install is already running
	}
	go func() {
		defer a.pwshInstalling.Store(false)
		emit := func(line string) { wruntime.EventsEmit(a.ctx, "pwsh-install:log", line) }
		if err := deps.InstallPwsh(a.ctx, emit); err != nil {
			wruntime.EventsEmit(a.ctx, "pwsh-install:error", err.Error())
			return
		}
		wruntime.EventsEmit(a.ctx, "pwsh-install:done")
	}()
}

// winStatePath is where per-window state (model, Remote Control) is persisted.
func (a *App) winStatePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "windows.json")
}

// litellmConfigPath is where the generated LiteLLM config.yaml is written.
func (a *App) litellmConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "litellm.yaml")
}

// ensureRouter starts the LiteLLM proxy, injecting provider keys, and errors
// (without starting anything) if a required key is missing. If the proxy is
// already running but the resolved config has since drifted — a routed model or
// its key was added after start — it restarts on the same port so the new model
// list takes effect (otherwise that model would 404).
func (a *App) ensureRouter() error {
	a.routerMu.Lock()
	defer a.routerMu.Unlock()
	yaml, env, _, err := a.routerConfigAndEnv()
	if err != nil {
		return err
	}
	h := hashConfig(yaml, env)
	if a.router.Running() {
		if h == a.routerHash {
			return nil // already serving exactly this config
		}
		_ = a.router.Stop() // config drifted; restart with the new model list
	}
	p := a.litellmConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, yaml, 0o600); err != nil {
		return err
	}
	// The generated config references the strip_thinking callback; write the
	// module next to the yaml so litellm (run from this dir) can import it.
	hookPath := filepath.Join(filepath.Dir(p), router.HookFile)
	if err := os.WriteFile(hookPath, router.HookSource(), 0o644); err != nil {
		return err
	}
	a.router.ConfigPath = p
	a.router.Env = env
	// Kept across restarts (only the next Start truncates it) so a failed boot
	// can be read after the fact; the GUI has no stderr of its own to show.
	a.router.LogPath = filepath.Join(filepath.Dir(p), "litellm.log")
	if err := a.router.Start(); err != nil {
		return err
	}
	// 60s wall-clock, matching delegate.StartProxy. A healthy start measures
	// ~12s on Windows with 17 Ollama models.
	ctx := a.ctx
	if ctx == nil { // tests drive ensureRouter without Wails' startup
		ctx = context.Background()
	}
	if err := a.router.WaitHealthy(ctx, 60*time.Second); err != nil {
		_ = a.router.Stop() // reset so a later launch can retry
		a.routerHash = ""
		return fmt.Errorf("LiteLLM did not become healthy: %w", err)
	}
	a.routerHash = h
	return nil
}

// hashConfig fingerprints the generated yaml plus the (order-independent) env so
// ensureRouter can tell whether the running proxy is serving the current config.
func hashConfig(yaml []byte, env []string) string {
	sorted := append([]string(nil), env...)
	sort.Strings(sorted)
	h := sha256.New()
	h.Write(yaml)
	for _, e := range sorted {
		h.Write([]byte{0})
		h.Write([]byte(e))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// GetCompanionConfig returns the current companion configuration for the
// frontend's settings panel.
func (a *App) GetCompanionConfig() CompanionConfig {
	a.companionMu.Lock()
	defer a.companionMu.Unlock()
	return a.companion
}

// saveAndSyncCompanion mutates the in-memory companion config under lock,
// clamps it, and persists it to disk.
func (a *App) saveAndSyncCompanion(mut func(*CompanionConfig)) error {
	a.companionMu.Lock()
	mut(&a.companion)
	a.companion = a.companion.clamped()
	c := a.companion
	a.companionMu.Unlock()
	return saveCompanionConfig(c)
}

// mediaHandler is the asset server's fallback handler: wails calls it for any
// GET the embedded assets answer with os.ErrNotExist. It serves user-supplied
// media files from disk, addressed by ids this process registered itself —
// never by a path taken from the request.
//
// Unexported deliberately: main.go is in this package and can call it, while
// an exported method would be bound into TypeScript and force the generator to
// render http.Handler.
func (a *App) mediaHandler() http.Handler { return a.packMediaHandler() }

func (a *App) startWS() {
	ln, err := stableListen(filepath.Join(filepath.Dir(configPath()), "listen-port"))
	if err != nil {
		return
	}
	a.wsPort = ln.Addr().(*net.TCPAddr).Port
	a.wsListener = ln
	mux := http.NewServeMux()
	overlayRoutesFn(a, mux)
	mux.HandleFunc("/ws", wsterm.Handler(a.wsToken, func() (*ptybridge.Bridge, error) {
		a.mu.Lock()
		cur := a.current
		a.mu.Unlock()
		if cur == "" {
			return nil, fmt.Errorf("no session selected")
		}
		b, err := ptybridge.Attach(a.cfg.TmuxSession, 50, 200)
		if err != nil {
			return nil, err
		}
		if cur != "" {
			_ = b.SelectWindow(cur)
		}
		return b, nil
	}))
	mux.HandleFunc("/notify", func(w http.ResponseWriter, r *http.Request) {
		if a.wsToken != "" && subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(a.wsToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		a.handleNotify(body)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/stop", a.stopHandler())
	mux.HandleFunc("/mcp", a.mcpHandler()) // room tools, bearer token per session (rooms spec §10.1)
	go func() { _ = http.Serve(ln, mux) }()
}

// WSPort returns the local websocket port for the terminal stream.
func (a *App) WSPort() int { return a.wsPort }

// WSToken returns the per-run token the frontend must present on the /ws stream.
func (a *App) WSToken() string { return a.wsToken }

// snapshotModels returns a copy of the catalog under lock, each model resolved
// against its provider (safe to range lock-free).
func (a *App) snapshotModels() []config.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]config.Model, 0, len(a.cfg.Models))
	for _, m := range a.cfg.Models {
		out = append(out, a.cfg.ResolveModel(m))
	}
	return out
}

// modelByID looks up a model under lock, resolved against its provider.
func (a *App) modelByID(id string) (config.Model, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m, ok := a.cfg.Model(id)
	if !ok {
		return config.Model{}, false
	}
	return a.cfg.ResolveModel(m), true
}

// Config returns all models for the picker (native + routed), each flagged
// Routed and Ready (key present for routed; native always ready).
func (a *App) Config() []ModelInfo {
	a.mu.Lock()
	def := a.cfg.DefaultModel
	a.mu.Unlock()
	out := []ModelInfo{}
	// One cache for the whole sweep: this runs on load and after EVERY model or
	// provider mutation in the admin drawer, and each uncached ref is a
	// /usr/bin/security spawn.
	creds := map[string]bool{}
	for _, m := range a.snapshotModels() {
		ready, _ := modelReadyWith(m, creds)
		out = append(out, ModelInfo{
			ID: m.ID, Label: m.Label, Routed: m.IsRouted(), Ready: ready,
			Default: m.ID == def, Provider: m.Provider,
		})
	}
	return out
}

// KeyInfo is a provider key slot for the admin panel.
type KeyInfo struct {
	Env      string `json:"env"`
	Set      bool   `json:"set"`
	Optional bool   `json:"optional"`
}

// ProviderInfo describes one definable provider type for the admin panel.
type ProviderInfo struct {
	Type     string `json:"type"`     // "opencode-go" | "bedrock" | "ollama-cloud"
	Defined  bool   `json:"defined"`  // [[providers]] entry exists
	Active   bool   `json:"active"`   // defined && required keys set
	APIBase  string `json:"apiBase"`  // zen or Ollama (default prefilled when undefined)
	Region   string `json:"region"`   // bedrock
	ModelCnt int    `json:"modelCnt"` // catalog models of this type (for remove confirm)
}

// KeyStatus lists credential slots for the DEFINED providers. Slots appear the
// moment a provider is defined — before any of its models exist — which is the
// whole point of the provider-first flow.
func (a *App) KeyStatus() []KeyInfo {
	a.mu.Lock()
	providers := append([]config.Provider{}, a.cfg.Providers...)
	a.mu.Unlock()
	out := []KeyInfo{}
	add := func(ref string, optional bool) {
		v, err := secrets.Get(ref)
		out = append(out, KeyInfo{Env: ref, Set: err == nil && v != "", Optional: optional})
	}
	for _, p := range providers {
		switch p.Type {
		case config.ProviderOpencodeGo:
			add(config.ZenKeyEnv, false)
		case config.ProviderBedrock:
			add(config.AWSAccessKeyEnv, false)
			add(config.AWSSecretKeyEnv, false)
			add(config.AWSSessionTokenEnv, true)
		case config.ProviderOllama:
			add(config.OllamaKeyEnv, false)
		}
	}
	return out
}

// DiscoverBedrockModels lists the text models the stored AWS credentials can
// invoke in region (default us-east-1), for one-click add to the catalog. Reads
// the AWS keys from the keychain — set them in Providers first.
func (a *App) DiscoverBedrockModels(region string) ([]bedrock.Model, error) {
	ak, _ := secrets.Get(config.AWSAccessKeyEnv)
	sk, _ := secrets.Get(config.AWSSecretKeyEnv)
	token, _ := secrets.Get(config.AWSSessionTokenEnv) // optional
	return bedrock.ListModels(a.ctx, ak, sk, token, region)
}

// DiscoverZenModels lists the models the stored ZEN_KEY can use on the defined
// OpenCode Zen provider.
func (a *App) DiscoverZenModels() ([]zen.Model, error) {
	a.mu.Lock()
	p, ok := a.cfg.ProviderByType(config.ProviderOpencodeGo)
	a.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("define the OpenCode Zen provider first")
	}
	key, _ := secrets.Get(config.ZenKeyEnv)
	return zen.ListModels(a.ctx, p.APIBase, key)
}

// OllamaModel is one discovered Ollama Cloud model. It carries the catalog ID
// and upstream already computed, so the drawer adds them verbatim rather than
// deriving either — its own derivation mangles dots and colons.
type OllamaModel struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Upstream string `json:"upstream"`
}

// DiscoverOllamaModels lists the models Ollama Cloud currently serves, and
// checks the stored key while it is there.
//
// The listing itself is anonymous, so it would succeed with no key at all. That
// is why the key check is bolted on here rather than trusted from the listing:
// discovery is the moment the other providers surface a bad key (Zen 401s,
// Bedrock fails signing), and without it Ollama's first sign of a wrong or
// revoked key would be a 401 from the proxy mid-turn, in a session the user has
// already opened.
func (a *App) DiscoverOllamaModels() ([]OllamaModel, error) {
	a.mu.Lock()
	p, ok := a.cfg.ProviderByType(config.ProviderOllama)
	a.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("define the Ollama Cloud provider first")
	}
	base := p.APIBase
	if base == "" {
		base = config.OllamaDefaultAPIBase
	}
	found, err := ollama.ListModels(a.ctx, base)
	if err != nil {
		return nil, err
	}
	// Read the key outside a.mu: secrets.Get hits the keychain and can block on
	// a macOS unlock prompt, and a.mu gates the whole app.
	key, _ := secrets.Get(config.OllamaKeyEnv)
	if err := ollama.VerifyKey(a.ctx, base, key); err != nil {
		return nil, fmt.Errorf("%s was rejected by %s — the model list is public, but launching needs a valid key", config.OllamaKeyEnv, base)
	}
	out := make([]OllamaModel, 0, len(found))
	for _, m := range found {
		up := config.NormalizeOllamaUpstream(m.ID)
		out = append(out, OllamaModel{ID: config.OllamaCatalogID(up), Label: m.Label, Upstream: up})
	}
	return out, nil
}

// SetKey stores a provider API key in the keychain.
func (a *App) SetKey(env, value string) error { return secrets.Set(env, value) }

// ClearKey removes a provider API key from the keychain.
func (a *App) ClearKey(env string) error { return secrets.Delete(env) }

// ModelInput is the add-model form payload.
type ModelInput struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Upstream string `json:"upstream"`
	APIBase  string `json:"apiBase"`
	KeyEnv   string `json:"keyEnv"`
	Region   string `json:"region"`
}

// ModelDetail is a full catalog row for the admin panel.
type ModelDetail struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Routed   bool   `json:"routed"`
	Upstream string `json:"upstream"`
	APIBase  string `json:"apiBase"`
	KeyEnv   string `json:"keyEnv"`
	Region   string `json:"region"`
	// ContextWindow is the resolved input window (the model's own, or the
	// fallback), so the panel can show what the meter is measuring against.
	ContextWindow   int `json:"contextWindow"`
	MaxOutputTokens int `json:"maxOutputTokens"`
	// AutoContinue is the effective setting; AutoContinueSet says the user
	// chose it (else it is the routed/native default); AutoContinueReady is
	// whether the installed Claude Code can run it at all.
	AutoContinue      bool `json:"autoContinue"`
	AutoContinueSet   bool `json:"autoContinueSet"`
	AutoContinueReady bool `json:"autoContinueReady"`
}

// Models returns the full catalog for the admin panel.
func (a *App) Models() []ModelDetail {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []ModelDetail{}
	for _, m := range a.cfg.Models {
		out = append(out, ModelDetail{
			ID: m.ID, Label: m.Label, Provider: m.Provider, Routed: m.IsRouted(),
			Upstream: m.Upstream, APIBase: m.APIBase, KeyEnv: m.KeyEnv, Region: m.Region,
			ContextWindow: m.ContextWindow(), MaxOutputTokens: m.MaxOutputTokens,
			AutoContinue: m.AutoContinueOn(), AutoContinueSet: m.AutoContinue != nil, AutoContinueReady: a.hookHTTP.Load(),
		})
	}
	return out
}

// ListProviders reports the definable provider types for the admin panel:
// whether each is defined, active (defined + required keys set), its stored
// endpoint/region, and how many catalog models use it (for remove confirm).
func (a *App) ListProviders() []ProviderInfo {
	a.mu.Lock()
	byType := map[string]config.Provider{}
	for _, p := range a.cfg.Providers {
		byType[p.Type] = p
	}
	modelCnt := map[string]int{}
	for _, m := range a.cfg.Models {
		modelCnt[m.Provider]++
	}
	a.mu.Unlock()

	// secrets.Get hits the keychain and can block on a macOS unlock prompt;
	// do it lock-free so it can't freeze the whole app (a.mu gates everything).
	keySet := func(ref string) bool { v, err := secrets.Get(ref); return err == nil && v != "" }
	out := []ProviderInfo{}
	for _, t := range config.DefinableProviderTypes {
		p, defined := byType[t]
		info := ProviderInfo{Type: t, Defined: defined, APIBase: p.APIBase, Region: p.Region, ModelCnt: modelCnt[t]}
		if !defined {
			switch t {
			case config.ProviderOpencodeGo:
				info.APIBase = config.ZenDefaultAPIBase
			case config.ProviderOllama:
				info.APIBase = config.OllamaDefaultAPIBase
			}
		}
		switch t {
		case config.ProviderOpencodeGo:
			info.Active = defined && keySet(config.ZenKeyEnv)
		case config.ProviderBedrock:
			info.Active = defined && keySet(config.AWSAccessKeyEnv) && keySet(config.AWSSecretKeyEnv)
		case config.ProviderOllama:
			// Key PRESENCE only: Ollama's listing endpoint is anonymous, so
			// nothing here has ever exercised the key. The drawer says "key
			// stored" rather than "active" for this provider so the difference
			// is not hidden.
			info.Active = defined && keySet(config.OllamaKeyEnv)
		}
		out = append(out, info)
	}
	return out
}

// AddProvider defines a new provider entry, persisting before it is committed
// to the in-memory catalog.
func (a *App) AddProvider(ptype, apiBase, region string) error {
	ptype = strings.TrimSpace(ptype)
	if !slices.Contains(config.DefinableProviderTypes, ptype) {
		return fmt.Errorf("unknown provider type %q", ptype)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.cfg.ProviderByType(ptype); ok {
		return fmt.Errorf("provider %q already defined", ptype)
	}
	p := config.Provider{Type: ptype}
	switch ptype {
	case config.ProviderOpencodeGo:
		p.APIBase = strings.TrimSpace(apiBase)
		if p.APIBase == "" {
			p.APIBase = config.ZenDefaultAPIBase
		}
	case config.ProviderBedrock:
		p.Region = strings.TrimSpace(region)
		if p.Region == "" {
			p.Region = "us-east-1"
		}
	case config.ProviderOllama:
		p.APIBase = strings.TrimSpace(apiBase)
		if p.APIBase == "" {
			p.APIBase = config.OllamaDefaultAPIBase
		}
	}
	next := a.cfg
	next.Providers = append(append([]config.Provider{}, a.cfg.Providers...), p)
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// RemoveProvider drops a provider entry and its models, persisting before it
// is committed to the in-memory catalog. Refuses if one of its models is the
// default model.
func (a *App) RemoveProvider(ptype string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.cfg.ProviderByType(ptype); !ok {
		return fmt.Errorf("provider %q not defined", ptype)
	}
	for _, m := range a.cfg.Models {
		if m.Provider == ptype && m.ID == a.cfg.DefaultModel {
			return fmt.Errorf("cannot remove %s: its model %q is the default model", ptype, m.ID)
		}
	}
	next := a.cfg
	next.Providers = nil
	for _, p := range a.cfg.Providers {
		if p.Type != ptype {
			next.Providers = append(next.Providers, p)
		}
	}
	next.Models = nil
	for _, m := range a.cfg.Models {
		if m.Provider != ptype {
			next.Models = append(next.Models, m)
		}
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// providerDefined reports whether ptype has a [[providers]] entry. Caller must
// hold a.mu.
func (a *App) providerDefined(ptype string) (config.Provider, bool) {
	return a.cfg.ProviderByType(ptype)
}

// AddModel validates and appends a catalog model, persisting before it is
// committed to the in-memory catalog.
func (a *App) AddModel(in ModelInput) error {
	in.ID = strings.TrimSpace(in.ID)
	in.Provider = strings.TrimSpace(in.Provider)
	if in.ID == "" || in.Provider == "" {
		return fmt.Errorf("id and provider are required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch in.Provider {
	case config.ProviderAnthropic:
		in.Upstream, in.APIBase, in.KeyEnv, in.Region = "", "", "", "" // native carries no routed fields
	case config.ProviderBedrock:
		// Credentials come from the shared AWS_* keychain refs (set in Providers),
		// so no key_env/api_base — only the bedrock/ model string; region is
		// per-model (from discovery/form) and defaults from the provider entry
		// at resolution time if left empty.
		if _, ok := a.providerDefined(config.ProviderBedrock); !ok {
			return fmt.Errorf("define the Bedrock provider in Providers first")
		}
		in.Upstream = strings.TrimSpace(in.Upstream)
		if in.Upstream == "" {
			return fmt.Errorf("bedrock models require upstream (bedrock/<model-id>)")
		}
		in.Upstream = config.NormalizeBedrockUpstream(in.Upstream)
		in.APIBase, in.KeyEnv = "", "" // region kept: per-model, from discovery or form
	case config.ProviderOpencodeGo:
		if _, ok := a.providerDefined(config.ProviderOpencodeGo); !ok {
			return fmt.Errorf("define the OpenCode Zen provider in Providers first")
		}
		if in.Upstream == "" {
			return fmt.Errorf("routed models require upstream")
		}
		in.APIBase, in.KeyEnv, in.Region = "", "", "" // provider supplies these
	case config.ProviderOllama:
		if _, ok := a.providerDefined(config.ProviderOllama); !ok {
			return fmt.Errorf("define the Ollama Cloud provider in Providers first")
		}
		in.Upstream = strings.TrimSpace(in.Upstream)
		if in.Upstream == "" {
			return fmt.Errorf("ollama models require upstream (the model name, e.g. glm-5.3)")
		}
		in.Upstream = config.NormalizeOllamaUpstream(in.Upstream)
		// The ID is DERIVED, never taken from the form: the drawer's manual-add
		// path mangles dots and colons, so the same model added two ways would
		// otherwise land as two catalog rows pointing at one upstream.
		in.ID = config.OllamaCatalogID(in.Upstream)
		in.APIBase, in.KeyEnv, in.Region = "", "", "" // provider supplies these
	default:
		return fmt.Errorf("unknown provider %q", in.Provider)
	}
	if _, ok := a.cfg.Model(in.ID); ok {
		return fmt.Errorf("model %q already exists", in.ID)
	}
	next := a.cfg
	next.Models = append(append([]config.Model{}, a.cfg.Models...), config.Model{
		ID: in.ID, Label: in.Label, Provider: in.Provider,
		Upstream: in.Upstream, APIBase: in.APIBase, KeyEnv: in.KeyEnv, Region: in.Region,
		// Limits are left unset: a hand-added routed model has none to report,
		// and ContextWindow() supplies the conservative fallback.
	})
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next // commit only after successful persist
	return nil
}

// RemoveModel drops a model (never the default), persisting before it is
// committed to the in-memory catalog.
func (a *App) RemoveModel(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id == a.cfg.DefaultModel {
		return fmt.Errorf("cannot remove the default model")
	}
	kept := make([]config.Model, 0, len(a.cfg.Models))
	found := false
	for _, m := range a.cfg.Models {
		if m.ID == id {
			found = true
			continue
		}
		kept = append(kept, m)
	}
	if !found {
		return fmt.Errorf("model %q not found", id)
	}
	next := a.cfg
	next.Models = kept
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// startSession creates a session window for model m in folder, running claude
// with extraArgs (nil = fresh; []string{"--resume", id} = resume), records it in
// the registry, and sets a.current. Native vs routed env handled here.
func (a *App) startSession(folder string, m config.Model, extraArgs []string) (SessionInfo, error) {
	var env map[string]string
	var err error
	if m.IsRouted() {
		if ok, ref := modelReady(m); !ok {
			return SessionInfo{}, fmt.Errorf("model %q needs key: set %s in Providers", m.ID, ref)
		}
		if err = a.ensureRouter(); err != nil {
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
	if serr := a.windows.Set(w.ID, winstate.Record{Model: m.ID, SessionID: sid, Tag: tag}); serr != nil {
		a.reportError(fmt.Sprintf("could not record the model for %s: %v", name, serr))
	}
	a.mu.Lock()
	a.sessions[w.ID] = &sessionRec{
		Name: name, Cwd: folder, Model: m.ID, Provider: m.Provider, LaunchedAt: a.now(), Status: "active",
		StatusSinceMs: a.now().UnixMilli(), ClaudeSessionID: sid, Tag: tag,
	}
	a.current = w.ID
	a.mu.Unlock()
	a.ledger.watch(folder, sid)
	return SessionInfo{WindowID: w.ID, Name: w.Name, Model: m.ID}, nil
}

// LaunchSession launches a session; remoteControl additionally enables Remote
// Control at claude startup (native Anthropic sessions only).
func (a *App) LaunchSession(folder, modelID string, remoteControl bool) (SessionInfo, error) {
	return a.launchWith(folder, modelID, remoteControl, nil)
}

// launchWith is LaunchSession with extra claude arguments in front (resume
// passes --resume <id>).
func (a *App) launchWith(folder, modelID string, remoteControl bool, extra []string) (SessionInfo, error) {
	m, ok := a.modelByID(modelID)
	if !ok {
		err := fmt.Errorf("unknown model %q", modelID)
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
	s, err := a.startSession(folder, m, extra)
	if err != nil {
		a.reportError(fmt.Sprintf("could not launch %s: %v", filepath.Base(folder), err))
		return s, err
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
		// transient failure. Skip this tick; the next poll retries.
		return nil
	}
	a.reconcile(ws)
	var out []SessionInfo
	for _, w := range ws {
		out = append(out, SessionInfo{WindowID: w.ID, Name: w.Name})
	}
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
	var cwd, sid string
	if r := a.sessions[windowID]; r != nil {
		cwd, sid = r.Cwd, r.ClaudeSessionID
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

// PickFolder opens a native directory picker and returns the chosen absolute
// path, or "" if the user cancels.
func (a *App) PickFolder() (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "Choose project folder",
	})
}

// SwapModel changes a session's model in place: it kills the window and
// relaunches `claude --resume <id>` under the new model, same conversation.
// Everything that can fail (routed key, router startup) is checked BEFORE the
// old window is killed, so a failed swap never destroys the session.
func (a *App) SwapModel(windowID, newModelID string) (SessionInfo, error) {
	m, ok := a.modelByID(newModelID)
	if !ok {
		err := fmt.Errorf("unknown model %q", newModelID)
		a.reportError(err.Error())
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
	oldRC := old.RemoteControl
	a.mu.Unlock()

	// Pre-flight (before killing): routed models need a key + a healthy router.
	if m.IsRouted() {
		if ok, ref := modelReady(m); !ok {
			err := fmt.Errorf("model %q needs key: set %s in Providers", m.ID, ref)
			a.reportError(err.Error())
			return SessionInfo{}, err
		}
		if err := a.ensureRouter(); err != nil {
			a.reportError(fmt.Sprintf("could not start the model router: %v", err))
			return SessionInfo{}, err
		}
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
	info, err := a.startSession(cwd, m, extra)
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
	return info, nil
}
