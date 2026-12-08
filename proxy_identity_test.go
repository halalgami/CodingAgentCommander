package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/zalando/go-keyring"
)

// Owner report 2026-12-06: after a Commander restart, sessions still running
// in tmux had no proxy, and a new one would have had a new port and key —
// which those sessions' environment doesn't know. The proxy keeps its key and
// (when free) its port across restarts, and starts when routed sessions survive.

func TestProxyKeyPersistsAcrossRuns(t *testing.T) {
	keyring.MockInit()
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	k1, _ := NewApp().loadProxyIdentity()
	k2, _ := NewApp().loadProxyIdentity()
	if k1 == "" || k1 != k2 {
		t.Errorf("key changed across runs: %q vs %q", k1, k2)
	}
	if v, _ := secrets.Get(proxyKeyRef); v != k1 {
		t.Errorf("key not in the keychain")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("COMMANDER_STATE_DIR"), "proxy-key")); err == nil {
		t.Error("the key must not be written to a file")
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

func TestProxyPortReusedWhenFree(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a := NewApp()
	p := freeTCPPort(t)
	a.saveProxyPort(p)
	if _, got := NewApp().loadProxyIdentity(); got != p {
		t.Errorf("port %d not reused: got %d", p, got)
	}
	fi, err := os.Stat(filepath.Join(dir, "proxy-port"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("port file: %v %v", fi, err)
	}
}

func TestProxyPortBusyFallsBackToFree(t *testing.T) {
	shortPortWait(t)
	keyring.MockInit()
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	NewApp().saveProxyPort(busy)
	if _, got := NewApp().loadProxyIdentity(); got != 0 {
		t.Errorf("busy port %d reused: got %d", busy, got)
	}
	_ = os.WriteFile(filepath.Join(os.Getenv("COMMANDER_STATE_DIR"), "proxy-port"), []byte("garbage"), 0o600)
	if _, got := NewApp().loadProxyIdentity(); got != 0 {
		t.Errorf("garbage port file: got %d", got)
	}
	_ = strconv.Itoa
}

func TestStartupStartsProxyForSurvivingRoutedSession(t *testing.T) {
	keyring.MockInit() // never the real keychain
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a := NewApp()
	a.initProxyIdentity()
	a.proxyReused = true // the previous run's port is free
	var calls atomic.Int32
	a.routerUp = func() error { calls.Add(1); return nil }
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "native", Provider: "anthropic"},
		"@2": {Name: "routed", Provider: "ollama-cloud"},
	}
	a.resumeRoutedSessions()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if calls.Load() != 1 {
		t.Errorf("proxy started %d times", calls.Load())
	}
}

func TestStartupLeavesProxyOffForNativeOnly(t *testing.T) {
	keyring.MockInit() // rotation writes the key: never the real keychain
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a := NewApp()
	a.initProxyIdentity()
	var calls atomic.Int32
	a.routerUp = func() error { calls.Add(1); return nil }
	a.sessions = map[string]*sessionRec{"@1": {Name: "native", Provider: "anthropic"}}
	a.resumeRoutedSessions()
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != 0 {
		t.Errorf("proxy started for native sessions only")
	}
}

// Security review: a key that outlives Commander is sent to a port nobody owns
// while it is closed. It is reused only when needed — routed sessions survived
// and the old port is free — and replaced otherwise, so a captured key dies.
func shortPortWait(t *testing.T) {
	old := portWait
	portWait = 200 * time.Millisecond
	t.Cleanup(func() { portWait = old })
}

func identityApp(t *testing.T, sessions map[string]*sessionRec, portFree bool) (*App, string, int) {
	t.Helper()
	shortPortWait(t)
	keyring.MockInit()
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	old := "oldkey000000000000000000000000000000000000000000"
	_ = secrets.Set(proxyKeyRef, old)
	var hold net.Listener
	p := freeTCPPort(t)
	if !portFree {
		var err error
		if hold, err = net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { hold.Close() })
	}
	a := NewApp()
	a.saveProxyPort(p)
	a.initProxyIdentity()
	a.sessions = sessions
	a.routerUp = func() error { return nil }
	return a, old, p
}

func TestNoRoutedSurvivorsRotatesKey(t *testing.T) {
	a, old, _ := identityApp(t, map[string]*sessionRec{"@1": {Provider: "anthropic"}}, true)
	a.resumeRoutedSessions()
	stored, _ := secrets.Get(proxyKeyRef)
	if a.masterKey == old || a.masterKey == "" || stored != a.masterKey || a.router.Port != 0 {
		t.Errorf("key %q stored %q port %d", a.masterKey, stored, a.router.Port)
	}
}

func TestRoutedSurvivorsPortBusyRotatesKey(t *testing.T) {
	a, old, _ := identityApp(t, map[string]*sessionRec{"@1": {Provider: "ollama-cloud"}}, false)
	a.resumeRoutedSessions()
	if a.masterKey == old || a.router.Port != 0 {
		t.Errorf("key kept with a busy port: %q port %d", a.masterKey, a.router.Port)
	}
}

func TestRoutedSurvivorsPortFreeKeepsKey(t *testing.T) {
	a, old, p := identityApp(t, map[string]*sessionRec{"@1": {Provider: "ollama-cloud"}}, true)
	a.resumeRoutedSessions()
	if a.masterKey != old || a.router.Port != p {
		t.Errorf("key %q port %d, want the old key on %d", a.masterKey, a.router.Port, p)
	}
}

// Security review: a failed start on the reused port rotates the key unless
// the failure is positively benign (Commander is quitting, or litellm never
// launched so nothing bound the port) — not decided by a later port probe.
func TestDropReusedIdentityRotatesUnlessBenign(t *testing.T) {
	a, old, p := identityApp(t, map[string]*sessionRec{"@1": {Provider: "ollama-cloud"}}, true)
	a.dropReusedIdentity(true) // litellm never ran
	if a.masterKey != old || a.router.Port != p {
		t.Fatalf("rotated on a benign failure: %q %d", a.masterKey, a.router.Port)
	}
	a.shuttingDown.Store(true)
	a.dropReusedIdentity(false) // a quit stopped the start
	if a.masterKey != old {
		t.Fatalf("rotated during shutdown")
	}
	a.shuttingDown.Store(false)
	a.dropReusedIdentity(false) // unhealthy for an unknown reason
	if a.masterKey == old || a.router.Port != 0 {
		t.Errorf("kept the key after an unexplained failure: %q %d", a.masterKey, a.router.Port)
	}
}

// Review #2: after a crash, the reaped litellm releases its port a moment
// later; the check waits briefly instead of calling the port taken.
func TestProxyPortWaitsForReapedProcess(t *testing.T) {
	keyring.MockInit()
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	NewApp().saveProxyPort(p)
	go func() { time.Sleep(300 * time.Millisecond); ln.Close() }()
	a := NewApp()
	a.reapedProxy = true // Commander just stopped its own orphaned proxy
	if _, got := a.loadProxyIdentity(); got != p {
		t.Errorf("port released after 300ms not reused: got %d", got)
	}
}

// Security review: if Commander didn't just reap its own proxy, whoever holds
// the port is not ours — no waiting for it to leave, the identity is dropped.
func TestProxyPortBusyWithoutReapNoWait(t *testing.T) {
	keyring.MockInit()
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	NewApp().saveProxyPort(p)
	go func() { time.Sleep(300 * time.Millisecond); ln.Close() }()
	start := time.Now()
	if _, got := NewApp().loadProxyIdentity(); got != 0 {
		t.Errorf("a stranger's port was waited for and reused: %d", got)
	}
	if time.Since(start) > 250*time.Millisecond {
		t.Errorf("waited %v", time.Since(start))
	}
}

// Security review: sessions connect to "localhost", which may resolve to ::1.
// A port held on [::1] alone counts as taken.
func TestPortFreeChecksIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback here")
	}
	defer ln.Close()
	if portFree(ln.Addr().(*net.TCPAddr).Port) {
		t.Error("a port held on [::1] reported free")
	}
}

// Review #3: surviving routed sessions that can't get their proxy back are
// reported, not dropped silently.
func TestSurvivorsWithoutProxyAreReported(t *testing.T) {
	a, _, _ := identityApp(t, map[string]*sessionRec{"@1": {Name: "AlgamTasks", Provider: "ollama-cloud"}}, false)
	em := &fakeEmitter{}
	a.emitter = em
	a.resumeRoutedSessions()
	found := false
	for _, e := range em.events {
		if e == "app:error" {
			found = true
		}
	}
	if !found {
		t.Errorf("no report: %v", em.events)
	}
}
