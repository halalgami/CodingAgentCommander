package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/proc"
)

// shutdownTimeout bounds the whole OnShutdown hook. Wails runs it on the main
// thread, so a step that never returns freezes the app and macOS offers only
// Force Quit. Twice (Nov 25 and Nov 29, 2026) Quit hung this way with no record
// of which step blocked, and both times every session was gone afterwards.
// (A force quit alone does not end a tmux server the app started — tested
// with a Cocoa applet — so what ended the sessions is still unknown; see
// tmuxState.)
const shutdownTimeout = 4 * time.Second

// shutdownTrace times each shutdown step into a log and, if the steps run
// past the deadline, writes every goroutine's stack there and exits — so a
// hang is both survived and attributed.
type shutdownTrace struct {
	mu    sync.Mutex
	w     io.Writer
	start time.Time
	cur   string // the step currently running
	timer *time.Timer
}

// newShutdownTrace starts the watchdog. exit is called after the dump when
// the deadline passes (os.Exit in the app; injectable for tests).
func newShutdownTrace(w io.Writer, timeout time.Duration, exit func()) *shutdownTrace {
	t := &shutdownTrace{w: w, start: time.Now()}
	t.logf("shutdown start (pid %d)", os.Getpid())
	t.timer = time.AfterFunc(timeout, func() {
		t.mu.Lock()
		cur := t.cur
		t.mu.Unlock()
		t.logf("shutdown hung in %q after %s; goroutine dump follows, then exit", cur, timeout)
		_ = pprof.Lookup("goroutine").WriteTo(w, 2)
		if f, ok := w.(interface{ Sync() error }); ok {
			_ = f.Sync()
		}
		exit()
	})
	return t
}

func (t *shutdownTrace) logf(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Fprintf(t.w, "%s +%dms %s\n", time.Now().Format(time.RFC3339), time.Since(t.start).Milliseconds(), fmt.Sprintf(format, args...))
}

// step runs fn as the named step and logs how long it took.
func (t *shutdownTrace) step(name string, fn func()) {
	t.mu.Lock()
	t.cur = name
	t.mu.Unlock()
	begin := time.Now()
	fn()
	t.logf("%s ok (%dms)", name, time.Since(begin).Milliseconds())
}

// done stops the watchdog after the last step.
func (t *shutdownTrace) done() {
	t.timer.Stop()
	t.logf("shutdown done")
}

// shutdownLogPath sits with Commander's other runtime state.
func shutdownLogPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "shutdown.log")
}

// openShutdownLog appends to the shutdown log, starting it fresh once it
// passes 1 MB so a dump per hang cannot grow it without bound. Falls back to
// io.Discard: logging must never be the reason quitting fails.
func openShutdownLog() (io.Writer, func()) {
	p := shutdownLogPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return io.Discard, func() {}
	}
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(p, flag, 0o600)
	if err != nil {
		return io.Discard, func() {}
	}
	return f, func() { _ = f.Close() }
}

// tmuxState is one line describing the default tmux server: its pid and how
// many windows it holds, or why that could not be read. Logged at every quit
// and launch: on Nov 29, 2026 every session vanished across a quit and it
// could not be told whether quitting or the next launch ended the server.
// Only counts are logged — no session names, folders or commands.
func tmuxState() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := proc.Hide(exec.CommandContext(ctx, "tmux", "display-message", "-p", "#{pid}")).Output()
	if err != nil {
		return "tmux: no server (" + strings.TrimSpace(err.Error()) + ")"
	}
	pid := strings.TrimSpace(string(out))
	wins, err := proc.Hide(exec.CommandContext(ctx, "tmux", "list-windows", "-a", "-F", "x")).Output()
	if err != nil {
		return "tmux: server pid " + pid + ", windows unknown"
	}
	return fmt.Sprintf("tmux: server pid %s, %d windows", pid, strings.Count(string(wins), "x"))
}

// logLaunch appends the launch and tmux state to the shutdown log, so a quit's
// record is always followed by the next launch's view of the same server.
func logLaunch() {
	w, closeLog := openShutdownLog()
	defer closeLog()
	fmt.Fprintf(w, "%s launch (pid %d) %s\n", time.Now().Format(time.RFC3339), os.Getpid(), tmuxState())
}
