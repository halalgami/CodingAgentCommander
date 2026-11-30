package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuf is a goroutine-safe buffer: the watchdog writes from its own
// goroutine while the test reads.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestShutdownTraceLogsEachStepInOrder(t *testing.T) {
	var buf syncBuf
	tr := newShutdownTrace(&buf, time.Minute, func() { t.Error("exit called on a fast shutdown") })
	var ran []string
	tr.step("first", func() { ran = append(ran, "first") })
	tr.step("second", func() { ran = append(ran, "second") })
	tr.done()

	if strings.Join(ran, ",") != "first,second" {
		t.Fatalf("ran %v", ran)
	}
	out := buf.String()
	for _, want := range []string{"shutdown start", "first ok", "second ok", "shutdown done"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "first ok") > strings.Index(out, "second ok") {
		t.Errorf("steps out of order:\n%s", out)
	}
	if strings.Contains(out, "goroutine ") {
		t.Errorf("fast shutdown dumped goroutines:\n%s", out)
	}
}

func TestShutdownTraceDumpsAndExitsWhenAStepHangs(t *testing.T) {
	var buf syncBuf
	exited := make(chan struct{})
	release := make(chan struct{})
	defer close(release)

	tr := newShutdownTrace(&buf, 50*time.Millisecond, func() { close(exited) })
	go tr.step("stuck", func() { <-release })

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("watchdog never fired")
	}
	out := buf.String()
	if !strings.Contains(out, `hung in "stuck"`) {
		t.Errorf("hang not attributed to the step:\n%s", out)
	}
	// The dump must name the blocked code so the next report is actionable.
	if !strings.Contains(out, "goroutine ") || !strings.Contains(out, "TestShutdownTraceDumpsAndExitsWhenAStepHangs") {
		t.Errorf("no usable goroutine dump:\n%.2000s", out)
	}
}

func TestShutdownTraceDoneStopsTheWatchdog(t *testing.T) {
	var buf syncBuf
	tr := newShutdownTrace(&buf, 30*time.Millisecond, func() { t.Error("exit called after done") })
	tr.step("quick", func() {})
	tr.done()
	time.Sleep(100 * time.Millisecond)
}

func TestTmuxStateNeverEmpty(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", t.TempDir()) // a socket dir with no server
	if s := tmuxState(); !strings.HasPrefix(s, "tmux: ") {
		t.Errorf("tmuxState = %q", s)
	}
}

// Rooms closes the network stack — the step most likely to block — so it runs
// last: the watchdog's early exit must never skip the ledger flush or the
// Stop-hook removal.
func TestShutdownStepsRunRoomsLast(t *testing.T) {
	order := shutdownStepOrder()
	if len(order) == 0 || order[len(order)-1] != "rooms" {
		t.Fatalf("order = %v, want rooms last", order)
	}
	pos := map[string]int{}
	for i, n := range order {
		pos[n] = i
	}
	for _, must := range []string{"ledger", "stop hook", "router", "ai calls"} {
		if _, ok := pos[must]; !ok || pos[must] > pos["rooms"] {
			t.Errorf("%q missing or after rooms: %v", must, order)
		}
	}
}
