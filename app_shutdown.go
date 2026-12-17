package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/hookmgr"
	"github.com/halalgami/CodingAgentCommander/internal/router"
)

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
		// Commander's own Ollama child (managed runtime or the user's CLI run
		// by Commander); the user's Ollama.app is never touched. Bounded: SIGTERM,
		// then SIGKILL after 2 s.
		{"local ollama", func() {
			a.stopLocalWork() // a running check and its scratch proxy
			a.lo.mu.Lock()
			rt := a.lo.rt
			a.lo.mu.Unlock()
			if rt != nil {
				rt.Stop()
			}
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
	a.shuttingDown.Store(true) // a proxy start cut short by the quit keeps the key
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
	_ = os.Remove(a.capSessionsPath())
}
