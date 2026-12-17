package main

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
)

// The host keeps the tmux server's identity beside the other generated state,
// so a Commander started during an outage can still reconnect.
func TestHostRemembersServerBesideWindowState(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", state)
	a := NewApp()
	a.configureHost()
	eh, ok := a.host.(*tmux.ExecHost)
	if !ok {
		t.Fatalf("host is %T", a.host)
	}
	want := filepath.Join(state, "tmux-server.json")
	if got := eh.StateFile(); got != want {
		t.Fatalf("state file %q; want %q", got, want)
	}
}

// flakyHost lists its windows, or fails with err when set.
type flakyHost struct {
	tmux.Host
	mu      sync.Mutex
	windows []tmux.WindowState
	err     error
	origins map[string]tmux.Origin
	// duringOrigin runs inside WindowOrigin: a launch landing mid-repair.
	duringOrigin func(id string)
}

func (f *flakyHost) List(string) ([]tmux.WindowState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.windows, nil
}

func (f *flakyHost) WindowOrigin(id string) (tmux.Origin, bool) {
	if f.duringOrigin != nil {
		f.duringOrigin(id)
	}
	o, ok := f.origins[id]
	return o, ok
}

func (f *flakyHost) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func errorCount(fe *fakeEmitter) int {
	fe.mu.Lock()
	defer fe.mu.Unlock()
	n := 0
	for _, e := range fe.events {
		if e == "app:error" {
			n++
		}
	}
	return n
}

// While the server is alive but unreachable the list stays on screen, the
// saved window state is untouched, and the user is told why — once per outage.
func TestUnreachableTmuxKeepsSessionsAndSaysWhyOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	fe := &fakeEmitter{}
	a.emitter = fe
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	_ = a.windows.Set("@1", winstate.Record{Model: "a", SessionID: "s1", Tag: "t1"})
	h := &flakyHost{windows: []tmux.WindowState{{ID: "@1", Name: "A", Cwd: "/a"}}}
	a.host = h
	if got := a.ListSessions(); len(got) != 1 {
		t.Fatalf("reachable: %v", got)
	}
	down := fmt.Errorf("tmux list-windows: %w", tmux.ErrServerUnreachable)
	h.setErr(down)
	for i := 0; i < 2; i++ {
		if got := a.ListSessions(); len(got) != 1 || got[0].WindowID != "@1" {
			t.Fatalf("unreachable tick %d: %v; want the last known list", i, got)
		}
	}
	if n := errorCount(fe); n != 1 {
		t.Fatalf("%d error toasts over one outage; want 1", n)
	}
	if r, ok := a.windows.Get("@1"); !ok || r.SessionID != "s1" {
		t.Fatalf("window state lost during the outage: %+v %v", r, ok)
	}
	h.setErr(nil)
	a.ListSessions()
	h.setErr(down)
	a.ListSessions()
	if n := errorCount(fe); n != 2 {
		t.Fatalf("%d error toasts over two outages; want 2", n)
	}
}

// A live window with no saved record — lost to the 2026-12-16 prune, or never
// written — is re-identified from its own process and the record saved again.
func TestReconcileRepairsLostRecordFromProcess(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.cfg = config.Config{Models: []config.Model{{ID: "claude-opus-5-5", Provider: config.ProviderAnthropic}}}
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	a.host = &flakyHost{origins: map[string]tmux.Origin{
		"@5": {SessionID: "5573ed2e-8008-4101-a1a6-6dc93559289e", Tag: "ad119d4664a40cc5", Model: "claude-opus-5-5"},
		"@6": {SessionID: "0d958796-a86e-43ce-a3dd-e4d3002de76a", Tag: "e8bbd04431ad0b42", Model: "not-in-catalog", Routed: true},
		"@7": {SessionID: "wrong", Tag: "wrong"},
	}}
	_ = a.windows.Set("@7", winstate.Record{SessionID: "kept", Tag: "kept"})
	a.reconcile([]tmux.WindowState{{ID: "@5", Name: "X", Cwd: "/x"}, {ID: "@6", Name: "Y", Cwd: "/y"}, {ID: "@7", Name: "Z", Cwd: "/z"}})

	rec := a.sessions["@5"]
	if rec == nil || rec.ClaudeSessionID != "5573ed2e-8008-4101-a1a6-6dc93559289e" || rec.Tag != "ad119d4664a40cc5" ||
		rec.Model != "claude-opus-5-5" || rec.Provider != config.ProviderAnthropic {
		t.Fatalf("@5 not repaired: %+v", rec)
	}
	if r, _ := a.windows.Get("@5"); r.SessionID != rec.ClaudeSessionID || r.Tag != rec.Tag || r.Model != rec.Model {
		t.Fatalf("@5 repair not saved: %+v", r)
	}
	// A model the catalog does not know is not guessed; the ids still are.
	if r, _ := a.windows.Get("@6"); r.SessionID == "" || r.Tag == "" || r.Model != "" {
		t.Fatalf("@6: %+v", r)
	}
	// A saved record wins over what the process says.
	if r, _ := a.windows.Get("@7"); r.SessionID != "kept" || r.Tag != "kept" {
		t.Fatalf("@7 overwritten: %+v", r)
	}
}

// Starting Commander while tmux is unreachable must not reconcile an empty
// list: that prunes every window's saved state and the sidebar layout.
func TestStartupAdoptSkipsWhenTmuxUnreachable(t *testing.T) {
	a := NewApp()
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	_ = a.windows.Set("@1", winstate.Record{SessionID: "s1", Tag: "t1"})
	a.host = &flakyHost{err: fmt.Errorf("tmux list-windows: %w", tmux.ErrServerUnreachable)}
	a.adoptSurvivingWindows()
	if r, ok := a.windows.Get("@1"); !ok || r.SessionID != "s1" {
		t.Fatalf("startup pruned window state during an outage: %+v %v", r, ok)
	}
}

// A launch's record is authoritative. A repair that read the pane before the
// launch saved its record (and saw no tag) must not blank what the launch wrote.
func TestRepairNeverOverwritesALaunchRecord(t *testing.T) {
	a := NewApp()
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	h := &flakyHost{origins: map[string]tmux.Origin{"@9": {SessionID: "from-pane"}}}
	h.duringOrigin = func(id string) {
		_ = a.windows.Set(id, winstate.Record{SessionID: "from-launch", Tag: "launch-tag", Profile: "p"})
	}
	a.host = h
	a.repairLostRecords([]tmux.WindowState{{ID: "@9"}})
	if r, _ := a.windows.Get("@9"); r.SessionID != "from-launch" || r.Tag != "launch-tag" || r.Profile != "p" {
		t.Fatalf("repair overwrote the launch's record: %+v", r)
	}
}
