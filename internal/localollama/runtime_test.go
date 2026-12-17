//go:build !windows

package localollama

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestMain doubles as a fake `ollama serve`: run with FAKE_OLLAMA=1 it serves
// /api/version on OLLAMA_HOST, optionally ignores SIGTERM and spawns a
// grandchild (a runner, as the real server does).
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_OLLAMA") == "1" && len(os.Args) > 1 && os.Args[len(os.Args)-1] == "serve" {
		fakeServe()
		return
	}
	os.Exit(m.Run())
}

func fakeServe() {
	if os.Getenv("FAKE_IGNORE_TERM") == "1" {
		signal.Ignore(syscall.SIGTERM)
	}
	if f := os.Getenv("FAKE_CHILD_PIDFILE"); f != "" {
		c := exec.Command("sleep", "300")
		_ = c.Start()
		_ = os.WriteFile(f, []byte(strconv.Itoa(c.Process.Pid)), 0o644)
	}
	host := os.Getenv("OLLAMA_HOST")
	fmt.Fprintln(os.Stderr, "fake ollama serving on", host)
	if f := os.Getenv("FAKE_ENV_OUT"); f != "" {
		_ = os.WriteFile(f, []byte("OLLAMA_HOST="+host+"\nOLLAMA_NUM_PARALLEL="+os.Getenv("OLLAMA_NUM_PARALLEL")+"\n"), 0o644)
	}
	http.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"version":"0.40.21"}`) })
	_ = http.ListenAndServe(host, nil)
}

// fakeOllama serves /api/version on a random loopback port.
func fakeOllama(t *testing.T, version string) (int, *httptest.Server) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			fmt.Fprintf(w, `{"version":%q}`, version)
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().(*net.TCPAddr).Port, s
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

// testDeps never touches 11434, /Applications, PATH or launchctl.
func testDeps(t *testing.T) Deps {
	dir := t.TempDir()
	return Deps{
		Ports:       []int{freePort(t)},
		StateDir:    filepath.Join(dir, "state"),
		ManagedDir:  filepath.Join(dir, "managed"),
		AppsRoots:   []string{filepath.Join(dir, "Applications")},
		LookPath:    func(string) (string, error) { return "", exec.ErrNotFound },
		Getenv:      func(string) string { return "" },
		Open:        func(string) error { return errors.New("no opener in tests") },
		Dial:        (&net.Dialer{}).DialContext,
		Interfaces:  func() ([]Iface, error) { return nil, nil },
		HTTP:        &http.Client{Timeout: 2 * time.Second},
		Platform:    "ok",
		StartWait:   5 * time.Second,
		ManagedPort: freePort(t),
	}
}

func TestDetectLoopbackOnly(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.40.21")
	d.Ports = []int{port}
	st := New(d).State(context.Background())
	if !st.Found || st.Base != fmt.Sprintf("http://127.0.0.1:%d", port) || len(st.Exposed) != 0 || st.Version != "0.40.21" {
		t.Fatalf("state = %+v", st)
	}
}

func TestDetectExposedIncludingIPv6Zone(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.40.21")
	d.Ports = []int{port}
	d.Interfaces = func() ([]Iface, error) {
		return []Iface{{Name: "en0", Addrs: []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("fe80::1")}}}, nil
	}
	var dialed []string
	d.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		if strings.HasPrefix(addr, "127.0.0.1:") {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		c1, c2 := net.Pipe()
		c2.Close()
		return c1, nil
	}
	st := New(d).State(context.Background())
	if strings.Join(st.Exposed, ",") != fmt.Sprintf("192.168.1.20:%d,[fe80::1%%en0]:%d", port, port) {
		t.Fatalf("exposed = %v (dialed %v)", st.Exposed, dialed)
	}
	if !strings.HasPrefix(st.Base, "http://127.0.0.1:") {
		t.Fatalf("base = %q", st.Base)
	}
}

func TestDetectPortOrderAndNonLoopbackHost(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.40.21")
	// Not on the default port; found through OLLAMA_HOST (loopback).
	d.Getenv = func(k string) string {
		if k == "OLLAMA_HOST" {
			return fmt.Sprintf("127.0.0.1:%d", port)
		}
		return ""
	}
	if st := New(d).State(context.Background()); !st.Found || !strings.HasSuffix(st.Base, fmt.Sprint(port)) {
		t.Fatalf("env port not probed: %+v", st)
	}
	// A LAN-only OLLAMA_HOST: not found on loopback, never used, never replaced.
	d.Getenv = func(k string) string {
		if k == "OLLAMA_HOST" {
			return "192.168.1.20:11434"
		}
		return ""
	}
	r := New(d)
	st := r.State(context.Background())
	if st.Found || st.NonLoopbackHost != "192.168.1.20:11434" {
		t.Fatalf("state = %+v", st)
	}
	if _, err := r.Ensure(context.Background(), true); !errors.Is(err, ErrNonLoopback) {
		t.Fatalf("Ensure err = %v", err)
	}
}

func TestDetectTooOld(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.11.9")
	d.Ports = []int{port}
	r := New(d)
	if st := r.State(context.Background()); !st.TooOld {
		t.Fatalf("state = %+v", st)
	}
	if _, err := r.Ensure(context.Background(), true); !errors.Is(err, ErrTooOld) {
		t.Fatalf("Ensure err = %v", err)
	}
}

func TestUserAppNotRunning(t *testing.T) {
	d := testDeps(t)
	_ = os.MkdirAll(filepath.Join(d.AppsRoots[0], "Ollama.app"), 0o755)
	var opened []string
	port, _ := fakeOllama(t, "0.40.21")
	d.Open = func(app string) error { opened = append(opened, app); d.Ports[0] = port; return nil }
	r := New(d)
	if st := r.State(context.Background()); st.UserInstalled != "app" || st.Found {
		t.Fatalf("state = %+v", st)
	}
	if _, err := r.Ensure(context.Background(), false); !errors.Is(err, ErrNeedsStart) {
		t.Fatalf("Ensure(false) = %v", err)
	}
	if len(opened) != 0 {
		t.Fatal("opened without permission")
	}
	r.d.Ports = d.Ports // the opener moved the port in the shared slice
	base, err := r.Ensure(context.Background(), true)
	if err != nil || len(opened) != 1 || opened[0] != "Ollama" || !strings.HasSuffix(base, fmt.Sprint(port)) {
		t.Fatalf("Ensure(true) = %q %v, opened %v", base, err, opened)
	}
	r.Stop() // must not touch the user's app (nothing to signal: it isn't ours)
}

func fakeCLI(t *testing.T, d *Deps) {
	exe, _ := os.Executable()
	d.LookPath = func(string) (string, error) { return exe, nil }
	t.Setenv("FAKE_OLLAMA", "1")
}

func TestUserCLIStartedAsLoopbackChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups")
	}
	d := testDeps(t)
	fakeCLI(t, &d)
	envOut := filepath.Join(t.TempDir(), "env")
	t.Setenv("FAKE_ENV_OUT", envOut)
	r := New(d)
	if st := r.State(context.Background()); st.UserInstalled != "cli" {
		t.Fatalf("state = %+v", st)
	}
	base, err := r.Ensure(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	env, _ := os.ReadFile(envOut)
	if !strings.Contains(string(env), "OLLAMA_HOST=127.0.0.1:") || !strings.Contains(string(env), "OLLAMA_NUM_PARALLEL=1") {
		t.Fatalf("child env = %s", env)
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("base = %q", base)
	}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestStopKillsGroupWithinBudget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups")
	}
	d := testDeps(t)
	fakeCLI(t, &d)
	t.Setenv("FAKE_IGNORE_TERM", "1")
	childPid := filepath.Join(t.TempDir(), "child")
	t.Setenv("FAKE_CHILD_PIDFILE", childPid)
	r := New(d)
	if _, err := r.Ensure(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(childPid)
	grandchild, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	start := time.Now()
	r.Stop()
	if time.Since(start) > 3*time.Second {
		t.Fatalf("Stop took %v", time.Since(start))
	}
	time.Sleep(200 * time.Millisecond)
	if grandchild > 0 && alive(grandchild) {
		syscall.Kill(grandchild, syscall.SIGKILL)
		t.Fatal("the runner child outlived Stop")
	}
	if _, err := os.Stat(filepath.Join(d.StateDir, "ollama.pid")); err == nil {
		t.Fatal("pidfile left behind")
	}
}

func TestReapStale(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups")
	}
	d := testDeps(t)
	fakeCLI(t, &d)
	r := New(d)
	if _, err := r.Ensure(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	pid := r.cmd.Process.Pid
	// Simulate a crash: forget the child without stopping it.
	r2 := New(d)
	r2.ReapStale()
	deadline := time.Now().Add(3 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		_, _ = r.cmd.Process.Wait()
		time.Sleep(50 * time.Millisecond)
	}
	if alive(pid) {
		t.Fatal("stale managed child not reaped")
	}
	// A pidfile naming an unrelated process is removed, never signalled.
	other := exec.Command("sleep", "30")
	_ = other.Start()
	defer other.Process.Kill()
	_ = os.MkdirAll(d.StateDir, 0o755)
	_ = os.WriteFile(filepath.Join(d.StateDir, "ollama.pid"), []byte(fmt.Sprintf(`{"pid":%d,"exe":"/nonexistent/ollama"}`, other.Process.Pid)), 0o600)
	New(d).ReapStale()
	if !alive(other.Process.Pid) {
		t.Fatal("an unrelated process was killed")
	}
	if _, err := os.Stat(filepath.Join(d.StateDir, "ollama.pid")); err == nil {
		t.Fatal("pidfile kept")
	}
}

func tarball(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func pinFor(t *testing.T, body []byte, version string) Pin {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(s.Close)
	sum := sha256.Sum256(body)
	return Pin{Version: version, URL: s.URL, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}
}

func TestManagedInstallAndStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups")
	}
	d := testDeps(t)
	exe, _ := os.Executable()
	self, _ := os.ReadFile(exe)
	d.Pin = pinFor(t, tarball(t, map[string]string{"ollama": string(self)}), "0.40.22")
	t.Setenv("FAKE_OLLAMA", "1")
	r := New(d)
	if st := r.State(context.Background()); !st.CanInstall || st.Installed {
		t.Fatalf("before install: %+v", st)
	}
	var got []Progress
	if err := r.Install(context.Background(), func(p Progress) { got = append(got, p) }); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no progress")
	}
	base, err := r.Ensure(context.Background(), false) // managed never asks
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if !strings.HasSuffix(base, fmt.Sprint(d.ManagedPort)) {
		t.Fatalf("base = %q, want the managed port %d", base, d.ManagedPort)
	}
	if b, _ := os.ReadFile(filepath.Join(d.StateDir, "ollama-port")); strings.TrimSpace(string(b)) != fmt.Sprint(d.ManagedPort) {
		t.Fatalf("saved port = %q", b)
	}
	if st := r.State(context.Background()); !st.Managed || !st.Installed {
		t.Fatalf("after start: %+v", st)
	}
	// Review 2026-12-15: the managed server's own output is kept, so a pull
	// that went to it can be traced (it used to be thrown away).
	var logged []byte
	for i := 0; i < 50; i++ {
		if logged, _ = os.ReadFile(filepath.Join(d.StateDir, "ollama.log")); bytes.Contains(logged, []byte("fake ollama serving")) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !bytes.Contains(logged, []byte("fake ollama serving")) {
		t.Fatalf("ollama.log = %q", logged)
	}
}

func TestManagedPortFallback(t *testing.T) {
	d := testDeps(t)
	ln, _ := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", d.ManagedPort))
	defer ln.Close()
	p, err := New(d).pickManagedPort()
	if err != nil || p == d.ManagedPort || p == 0 {
		t.Fatalf("port = %d %v", p, err)
	}
}

func TestInstallMismatchLeavesNothing(t *testing.T) {
	d := testDeps(t)
	pin := pinFor(t, tarball(t, map[string]string{"ollama": "x"}), "0.40.22")
	pin.SHA256 = strings.Repeat("0", 64)
	d.Pin = pin
	r := New(d)
	if err := r.Install(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(d.ManagedDir, "runtime"))
	for _, e := range entries {
		t.Errorf("left behind: %s", e.Name())
	}
}

func TestCancelInstall(t *testing.T) {
	d := testDeps(t)
	block := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-block
	}))
	defer s.Close()
	defer close(block)
	d.Pin = Pin{Version: "0.40.22", URL: s.URL, Size: 1 << 20, SHA256: strings.Repeat("a", 64)}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- New(d).Install(ctx, nil) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(d.ManagedDir, "runtime"))
	for _, e := range entries {
		t.Errorf("left behind: %s", e.Name())
	}
}

func TestPinBumpUsesOldUntilUpdate(t *testing.T) {
	d := testDeps(t)
	old := filepath.Join(d.ManagedDir, "runtime", "ollama-0.40.21")
	_ = os.MkdirAll(old, 0o755)
	_ = os.WriteFile(filepath.Join(old, "ollama"), []byte("#!/bin/sh\n"), 0o755)
	d.Pin = Pin{Version: "0.40.22"}
	r := New(d)
	st := r.State(context.Background())
	if !st.Installed || !st.UpdateAvailable || r.managedBinary() != filepath.Join(old, "ollama") {
		t.Fatalf("state = %+v bin = %s", st, r.managedBinary())
	}
	body := tarball(t, map[string]string{"ollama": "#!/bin/sh\n"})
	d.Pin = pinFor(t, body, "0.40.22")
	r = New(d)
	if err := r.Install(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old version kept after the update")
	}
}

func TestPlatformGates(t *testing.T) {
	d := testDeps(t)
	d.Platform = "intel"
	r := New(d)
	if st := r.State(context.Background()); st.CanInstall {
		t.Fatalf("intel can install: %+v", st)
	}
	if err := r.Install(context.Background(), nil); !errors.Is(err, ErrIntel) {
		t.Fatalf("err = %v", err)
	}
	d.Platform = "other"
	if st := New(d).State(context.Background()); st.CanInstall {
		t.Fatal("other OS can install a managed runtime")
	}
}

func TestVersionCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{{"0.11.9", "0.12.0", true}, {"0.12.0", "0.12.0", false}, {"0.40.21", "0.12.0", false}, {"1.0.0-rc1", "0.12.0", false}, {"garbage", "0.12.0", true}} {
		if versionLess(c.a, c.b) != c.less {
			t.Errorf("versionLess(%s,%s) != %v", c.a, c.b, c.less)
		}
	}
}

// Review 1: a Commander-started Ollama that died is started again, not
// reported as running.
func TestEnsureRestartsADeadChild(t *testing.T) {
	d := testDeps(t)
	fakeCLI(t, &d)
	r := New(d)
	if _, err := r.Ensure(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	first := r.cmd.Process.Pid
	syscall.Kill(-first, syscall.SIGKILL)
	<-r.done
	base, err := r.Ensure(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if r.cmd == nil || r.cmd.Process.Pid == first {
		t.Fatal("the dead child was reported as running")
	}
	if _, ok := r.version(context.Background(), r.port); !ok || !strings.HasSuffix(base, fmt.Sprint(r.port)) {
		t.Fatalf("restarted base %q doesn't answer", base)
	}
}

// Review 2: concurrent Ensure calls start one child, never two.
func TestConcurrentEnsureStartsOneChild(t *testing.T) {
	d := testDeps(t)
	fakeCLI(t, &d)
	r := New(d)
	var wg sync.WaitGroup
	bases := make([]string, 6)
	for i := range bases {
		wg.Add(1)
		go func(i int) { defer wg.Done(); bases[i], _ = r.Ensure(context.Background(), true) }(i)
	}
	wg.Wait()
	defer r.Stop()
	out, _ := exec.Command("pgrep", "-f", os.Args[0]+" serve").Output()
	if n := len(strings.Fields(string(out))); n != 1 {
		t.Fatalf("%d children running, want 1 (bases %v)", n, bases)
	}
	for _, b := range bases {
		if b != bases[0] || b == "" {
			t.Fatalf("bases differ: %v", bases)
		}
	}
}

// Review 6: updating the runtime while Commander's managed Ollama runs stops
// it before the old files go, and starts the new one again.
func TestInstallRestartsARunningManagedRuntime(t *testing.T) {
	d := testDeps(t)
	exe, _ := os.Executable()
	self, _ := os.ReadFile(exe)
	old := filepath.Join(d.ManagedDir, "runtime", "ollama-0.40.21")
	_ = os.MkdirAll(old, 0o755)
	_ = os.WriteFile(filepath.Join(old, "ollama"), self, 0o755)
	t.Setenv("FAKE_OLLAMA", "1")
	d.Pin = pinFor(t, tarball(t, map[string]string{"ollama": string(self)}), "0.40.22")
	r := New(d)
	if _, err := r.Ensure(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	oldPid := r.cmd.Process.Pid
	if err := r.Install(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if alive(oldPid) {
		t.Fatal("the old runtime kept running from deleted files")
	}
	if r.cmd == nil || !strings.Contains(r.managedBinary(), "ollama-0.40.22") {
		t.Fatalf("not restarted on the new version (cmd=%v bin=%s)", r.cmd != nil, r.managedBinary())
	}
}
