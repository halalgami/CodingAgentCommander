//go:build !windows

package tmux

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// healFixture starts a private server with one idle window, lists it once so
// the host learns the server, and returns the host, the server pid and the
// socket dir tmux made under TMUX_TMPDIR.
func healFixture(t *testing.T) (*ExecHost, int, string) {
	t.Helper()
	isolatedTmux(t)
	h := NewExecHost()
	h.SetStateFile(filepath.Join(t.TempDir(), "tmux-server.json"))
	if _, err := h.Launch(LaunchSpec{SessionName: "commander_test_heal", WindowName: "idle",
		Dir: t.TempDir(), Command: []string{"sh", "-c", "sleep 60"}}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	out, err := tmuxCmd("display-message", "-p", "#{pid}").Output()
	if err != nil {
		t.Fatalf("display-message: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	// A server whose socket is gone cannot be reached by kill-server; make sure
	// the test never leaves one behind.
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGTERM) })
	if ws, err := h.List("commander_test_heal"); err != nil || len(ws) != 1 {
		t.Fatalf("List before: %v %v", ws, err)
	}
	return h, pid, filepath.Join(os.Getenv("TMUX_TMPDIR"), fmt.Sprintf("tmux-%d", os.Getuid()))
}

// The 2026-12-16 incident: something deleted the socket dir while the server
// and every session kept running. Commander must reconnect, not report zero.
func TestListHealsDeletedSocket(t *testing.T) {
	h, _, sockDir := healFixture(t)
	if err := os.RemoveAll(sockDir); err != nil {
		t.Fatal(err)
	}
	ws, err := h.List("commander_test_heal")
	if err != nil || len(ws) != 1 {
		t.Fatalf("after socket removal: got %v, %v; want the 1 window back", ws, err)
	}
}

// When the server is alive but cannot be reached even after the heal, the
// answer is an error — an empty list makes the app prune every window's state.
func TestListUnreachableIsErrorNotEmpty(t *testing.T) {
	h, _, sockDir := healFixture(t)
	old := signalServer
	signalServer = func(int) error { return nil } // heal does nothing
	t.Cleanup(func() { signalServer = old })
	_ = os.RemoveAll(sockDir)
	ws, err := h.List("commander_test_heal")
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("got %v, %v; want ErrServerUnreachable", ws, err)
	}
}

// A server that really is gone means no windows: that is the normal case.
func TestListEmptyWhenServerGone(t *testing.T) {
	h, pid, _ := healFixture(t)
	if err := tmuxCmd("kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && syscall.Kill(pid, 0) == nil; i++ { // let it exit
		time.Sleep(20 * time.Millisecond)
	}
	ws, err := h.List("commander_test_heal")
	if err != nil || len(ws) != 0 {
		t.Fatalf("got %v, %v; want empty, no error", ws, err)
	}
}

// A remembered pid now held by some other process must never be signalled:
// SIGUSR1's default action terminates the receiver.
func TestHealNeverSignalsAReusedPid(t *testing.T) {
	isolatedTmux(t)
	state := filepath.Join(t.TempDir(), "tmux-server.json")
	b, _ := json.Marshal(ServerRef{PID: os.Getpid(), Start: "Thu Jan  1 00:00:00 1970",
		Socket: filepath.Join(os.Getenv("TMUX_TMPDIR"), "nope")})
	if err := os.WriteFile(state, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var signalled []int
	old := signalServer
	signalServer = func(pid int) error { signalled = append(signalled, pid); return nil }
	t.Cleanup(func() { signalServer = old })
	h := NewExecHost()
	h.SetStateFile(state)
	ws, err := h.List("commander_test_heal")
	if err != nil || len(ws) != 0 || len(signalled) != 0 {
		t.Fatalf("got %v, %v, signalled %v; want empty, no error, no signal", ws, err, signalled)
	}
}

// Commander restarted during the outage has no memory but the state file.
func TestRestartedHostHealsFromStateFile(t *testing.T) {
	h, _, sockDir := healFixture(t)
	_ = os.RemoveAll(sockDir)
	h2 := NewExecHost()
	h2.SetStateFile(h.stateFile)
	ws, err := h2.List("commander_test_heal")
	if err != nil || len(ws) != 1 {
		t.Fatalf("got %v, %v; want the 1 window back", ws, err)
	}
}

// Launching while the live server is unreachable would start a second server
// on the same socket path, and the old sessions could never be reached again.
func TestLaunchRefusesSecondServerWhileUnreachable(t *testing.T) {
	h, pid, sockDir := healFixture(t)
	old := signalServer
	signalServer = func(int) error { return nil }
	t.Cleanup(func() { signalServer = old })
	_ = os.RemoveAll(sockDir)
	_, err := h.Launch(LaunchSpec{SessionName: "commander_test_heal", WindowName: "two",
		Dir: t.TempDir(), Command: []string{"sh", "-c", "sleep 60"}})
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("Launch: %v; want ErrServerUnreachable", err)
	}
	if out, err := tmuxCmd("display-message", "-p", "#{pid}").Output(); err == nil {
		t.Fatalf("a server answers on the socket (pid %s, original %d): Launch started a second one",
			strings.TrimSpace(string(out)), pid)
	}
}

// secondServer starts another server on the (now free) default socket path,
// as a Terminal `tmux` or a stray test would after the purge, and returns its pid.
func secondServer(t *testing.T) int {
	t.Helper()
	if err := tmuxCmd("new-session", "-d", "-s", "other", "sleep 60").Run(); err != nil {
		t.Fatalf("second server: %v", err)
	}
	pid := answeringPid()
	if pid == 0 {
		t.Fatal("second server not answering")
	}
	return pid
}

// A different server now holds the path. Its "can't find session" is not
// "our windows are gone" — ours are still running — and our server must not
// be signalled: tmux would take the path back and strand the newcomer.
func TestOtherServerOnPathIsUnreachableNotEmpty(t *testing.T) {
	h, _, sockDir := healFixture(t)
	_ = os.RemoveAll(sockDir)
	var signalled []int
	old := signalServer
	signalServer = func(pid int) error { signalled = append(signalled, pid); return nil }
	t.Cleanup(func() { signalServer = old })
	other := secondServer(t)

	ws, err := h.List("commander_test_heal")
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("List: %v, %v; want ErrServerUnreachable", ws, err)
	}
	_, err = h.Launch(LaunchSpec{SessionName: "commander_test_heal", WindowName: "x",
		Dir: t.TempDir(), Command: []string{"sh", "-c", "sleep 60"}})
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("Launch: %v; want ErrServerUnreachable", err)
	}
	if len(signalled) != 0 {
		t.Fatalf("signalled %v while another server held the path", signalled)
	}
	if got := answeringPid(); got != other {
		t.Fatalf("path now answered by %d; want the other server %d", got, other)
	}
	// And the remembered server is not overwritten by the newcomer.
	if ref, _ := h.known(); ref.PID == other {
		t.Fatal("remembered the other server in place of ours")
	}
}

// If ps cannot say what the remembered pid is (fork failure under memory
// pressure, ps missing from PATH), that is not "gone": no prune, no new server.
func TestUnknownProcessIsUnreachableNotGone(t *testing.T) {
	h, _, sockDir := healFixture(t)
	_ = os.RemoveAll(sockDir)
	old := identify
	identify = func(int) (string, procState) { return "", procUnknown }
	t.Cleanup(func() { identify = old })
	if _, err := h.List("commander_test_heal"); !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("List: %v; want ErrServerUnreachable", err)
	}
	if _, err := h.Launch(LaunchSpec{SessionName: "commander_test_heal", WindowName: "x",
		Dir: t.TempDir(), Command: []string{"sh", "-c", "sleep 60"}}); !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("Launch: %v; want ErrServerUnreachable", err)
	}
}

// The start time is read in UTC, so a timezone change between runs does not
// make our server look like a different process.
func TestIdentityIgnoresTimezone(t *testing.T) {
	t.Setenv("TZ", "Asia/Bahrain")
	a, st := identify(os.Getpid())
	t.Setenv("TZ", "America/Los_Angeles")
	b, _ := identify(os.Getpid())
	if st != procOther || a == "" || a != b {
		t.Fatalf("start %q vs %q (state %v); want equal, procOther", a, b, st)
	}
}
