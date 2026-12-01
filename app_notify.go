package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/halalgami/CodingAgentCommander/internal/ledger/live"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
)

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
