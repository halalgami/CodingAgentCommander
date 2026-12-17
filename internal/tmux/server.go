package tmux

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// ErrServerUnreachable means the tmux server Commander was talking to is still
// running — same pid, same start time — but its socket cannot be reached.
//
// It is an error, never an empty list. On 2026-12-16 something deleted
// /private/tmp/tmux-501 while the server and all six sessions kept running;
// tmux answered "no server running", List read that as "no windows", and the
// app pruned every window's saved model, session id and tag.
var ErrServerUnreachable = errors.New("tmux server is running but its socket is missing")

// ServerRef identifies one tmux server process. Start is the process start
// time as ps reports it: with the pid it tells our server apart from a later
// process that happens to reuse the pid, which must never be signalled.
type ServerRef struct {
	PID    int    `json:"pid"`
	Start  string `json:"start"`
	Socket string `json:"socket"`
}

// rememberEvery bounds how often a reachable server is re-identified: once is
// not enough (the server can be restarted), every poll is wasteful.
var rememberEvery = 30 * time.Second

// SetStateFile sets where the host remembers the server, so a Commander
// started during an outage can still reconnect. Empty keeps it in memory only.
func (h *ExecHost) SetStateFile(path string) {
	h.srvMu.Lock()
	defer h.srvMu.Unlock()
	h.stateFile = path
	h.srvLoaded = false
}

// known returns the remembered server, loading the state file the first time.
func (h *ExecHost) known() (ServerRef, bool) {
	h.srvMu.Lock()
	defer h.srvMu.Unlock()
	if !h.srvLoaded {
		h.srvLoaded = true
		if h.srv.PID == 0 && h.stateFile != "" {
			if b, err := os.ReadFile(h.stateFile); err == nil {
				var r ServerRef
				if json.Unmarshal(b, &r) == nil {
					h.srv = r
				}
			}
		}
	}
	return h.srv, h.srv.PID > 0
}

// store records ref and persists it when it changed. Callers hold no lock.
func (h *ExecHost) store(ref ServerRef) {
	h.srvMu.Lock()
	defer h.srvMu.Unlock()
	h.srvLoaded = true
	if ref == h.srv {
		return
	}
	h.srv = ref
	if h.stateFile == "" {
		return
	}
	b, _ := json.Marshal(ref)
	if err := os.MkdirAll(filepath.Dir(h.stateFile), 0o755); err != nil {
		return
	}
	tmp := h.stateFile + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, h.stateFile)
	}
}

// Origin is what a window's own process says about how it was launched.
type Origin struct {
	SessionID string // Claude Code session id (--session-id / --resume)
	Tag       string // COMMANDER_TAG
	Model     string // ANTHROPIC_MODEL
	Routed    bool   // ANTHROPIC_BASE_URL was set: a proxied session
}

var (
	sessionArgRe = regexp.MustCompile(`--(?:session-id|resume)[ =]["']?([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`)
	tagEnvRe     = regexp.MustCompile(`(?:^|\s)COMMANDER_TAG=([0-9a-f]+)(?:\s|$)`)
	modelEnvRe   = regexp.MustCompile(`(?:^|\s)ANTHROPIC_MODEL=(\S+)`)
	baseURLEnvRe = regexp.MustCompile(`(?:^|\s)ANTHROPIC_BASE_URL=\S`)
)

// parseOrigin reads the session id from a pane's start command and the
// launch variables from its process listing (`ps eww`: argv then environ).
// Only these three names are looked at; the rest of the environment — which
// can hold credentials — is never kept or logged.
func parseOrigin(start, env string) Origin {
	var o Origin
	if m := sessionArgRe.FindStringSubmatch(start); m != nil {
		o.SessionID = m[1]
	}
	// Last match: ps prints argv before environ, and argv can carry text a
	// peer chose (a room name in --append-system-prompt).
	o.Tag = lastMatch(tagEnvRe, env)
	o.Model = lastMatch(modelEnvRe, env)
	o.Routed = baseURLEnvRe.MatchString(env)
	return o
}

func lastMatch(re *regexp.Regexp, s string) string {
	ms := re.FindAllStringSubmatch(s, -1)
	if len(ms) == 0 {
		return ""
	}
	return ms[len(ms)-1][1]
}

// StateFile is where the host remembers the server ("" for memory only).
func (h *ExecHost) StateFile() string {
	h.srvMu.Lock()
	defer h.srvMu.Unlock()
	return h.stateFile
}
