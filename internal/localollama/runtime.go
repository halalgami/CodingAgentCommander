// Package localollama finds, starts, installs and stops Ollama on this
// machine (Phase D), and later reads model sources and checks fit. It never
// talks to anything but loopback, except for downloads the user clicked.
package localollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/deps"
)

// The pinned managed runtime (D-E2) and the oldest Ollama Commander uses (D-E12).
const (
	Version      = "0.40.22"
	DarwinURL    = "https://github.com/ollama/ollama/releases/download/v0.40.22/ollama-darwin.tgz"
	DarwinSize   = 193525367
	DarwinSHA256 = "52d17a0e4611b998c30aab437361a93503e0a9d0c9dc89e8f7eec21794aaa042"
	MinVersion   = "0.12.0"
	DefaultPort  = 11434
)

var (
	ErrNotInstalled = errors.New("Ollama isn't installed")
	ErrNeedsStart   = errors.New("Ollama is installed but not running")
	ErrTooOld       = errors.New("Ollama is too old")
	ErrNonLoopback  = errors.New("Ollama listens only on a network address")
	ErrIntel        = errors.New("local models need an Apple Silicon Mac")
	ErrUnsupported  = errors.New("Commander installs Ollama on macOS only; install it from ollama.com")
)

// Pin is one downloadable runtime release.
type Pin struct {
	Version, URL string
	Size         int64
	SHA256       string
}

// DefaultPin is the pinned macOS release.
func DefaultPin() Pin {
	return Pin{Version: Version, URL: DarwinURL, Size: DarwinSize, SHA256: DarwinSHA256}
}

// Iface is a network interface with its addresses.
type Iface struct {
	Name  string
	Addrs []net.IP
}

// Deps is everything the runtime touches outside itself. Production uses
// DefaultDeps; tests inject all of it (never port 11434, /Applications, PATH
// or launchctl).
type Deps struct {
	Ports       []int // probed in order, before the saved and env ports
	StateDir    string
	ManagedDir  string
	AppsRoots   []string
	LookPath    func(string) (string, error)
	Getenv      func(string) string // the GUI session's env (launchctl on macOS)
	Open        func(app string) error
	Dial        func(ctx context.Context, network, addr string) (net.Conn, error)
	Interfaces  func() ([]Iface, error)
	HTTP        *http.Client
	Platform    string // ok | intel | other
	StartWait   time.Duration
	ManagedPort int
	Pin         Pin
}

// DefaultDeps is the real machine.
func DefaultDeps(stateDir string) Deps {
	home, _ := os.UserHomeDir()
	return Deps{
		Ports:       []int{DefaultPort},
		StateDir:    stateDir,
		ManagedDir:  deps.ManagedDir(),
		AppsRoots:   []string{"/Applications", filepath.Join(home, "Applications")},
		LookPath:    exec.LookPath,
		Getenv:      sessionGetenv,
		Open:        openApp,
		Dial:        (&net.Dialer{}).DialContext,
		Interfaces:  hostInterfaces,
		HTTP:        &http.Client{Timeout: time.Second},
		Platform:    platform(),
		StartWait:   20 * time.Second,
		ManagedPort: DefaultPort,
		Pin:         DefaultPin(),
	}
}

func platform() string {
	switch {
	case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
		return "ok"
	case runtime.GOOS == "darwin":
		return "intel"
	}
	return "other"
}

func hostInterfaces() ([]Iface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Iface
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		var ips []net.IP
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				ips = append(ips, n.IP)
			}
		}
		out = append(out, Iface{Name: i.Name, Addrs: ips})
	}
	return out, nil
}

// State is what the UI and the launch path need to know.
type State struct {
	Found           bool     `json:"found"`
	Managed         bool     `json:"managed"` // the answering server is Commander's child
	Installed       bool     `json:"installed"`
	CanInstall      bool     `json:"canInstall"`
	UpdateAvailable bool     `json:"updateAvailable"`
	TooOld          bool     `json:"tooOld"`
	Base            string   `json:"base"`
	Version         string   `json:"version"`
	Exposed         []string `json:"exposed"`
	UserInstalled   string   `json:"userInstalled"` // app | cli | ""
	NonLoopbackHost string   `json:"nonLoopbackHost"`
	Platform        string   `json:"platform"`
	MinVersion      string   `json:"minVersion"`
	PinVersion      string   `json:"pinVersion"`
	PinSize         int64    `json:"pinSize"`
}

// Progress is one install update.
type Progress struct {
	Phase       string `json:"phase"` // download | extract | done
	Done, Total int64
	Line        string `json:"line"`
}

// Runtime owns at most one child server (managed binary or the user's CLI).
type Runtime struct {
	d Deps
	// startMu serialises everything that may start or replace a child
	// (Ensure, StartUser, Install), so two callers can never start two.
	startMu sync.Mutex
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	port    int
	cached  State
}

// New makes a runtime. Nothing is probed until State or Ensure.
func New(d Deps) *Runtime {
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: time.Second}
	}
	if d.StartWait == 0 {
		d.StartWait = 20 * time.Second
	}
	if d.Pin.Version == "" {
		d.Pin = DefaultPin()
	}
	return &Runtime{d: d}
}

// Host is where local models run. Phase D has one: this machine.
type Host struct {
	ID, Label string
	Base      func() string
}

// ThisMac is the local host.
func ThisMac(r *Runtime) Host {
	return Host{ID: "this-mac", Label: "this Mac", Base: r.Base}
}

func (r *Runtime) pidPath() string  { return filepath.Join(r.d.StateDir, "ollama.pid") }
func (r *Runtime) portPath() string { return filepath.Join(r.d.StateDir, "ollama-port") }

// version probes one loopback port.
func (r *Runtime) version(ctx context.Context, port int) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/version", port), nil)
	resp, err := r.d.HTTP.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v) != nil || v.Version == "" {
		return "", false
	}
	return v.Version, true
}

// envHost parses OLLAMA_HOST into host and port ("" when unset).
func (r *Runtime) envHost() (host string, port int) {
	v := strings.TrimSpace(r.d.Getenv("OLLAMA_HOST"))
	if v == "" {
		return "", 0
	}
	v = strings.TrimPrefix(strings.TrimPrefix(v, "http://"), "https://")
	h, p, err := net.SplitHostPort(v)
	if err != nil {
		return v, DefaultPort
	}
	n, _ := strconv.Atoi(p)
	return strings.Trim(h, "[]"), n
}

func loopbackOrAny(host string) bool {
	switch host {
	case "", "localhost", "0.0.0.0", "::":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (r *Runtime) ports() []int {
	seen := map[int]bool{}
	var out []int
	add := func(p int) {
		if p > 0 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range r.d.Ports {
		add(p)
	}
	if b, err := os.ReadFile(r.portPath()); err == nil {
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		add(n)
	}
	if h, p := r.envHost(); h != "" && loopbackOrAny(h) {
		add(p)
	}
	return out
}

// State probes loopback (and dials this machine's own interface addresses on
// the found port, to warn when the server is reachable from the network).
func (r *Runtime) State(ctx context.Context) State {
	st := State{Platform: r.d.Platform, MinVersion: MinVersion, PinVersion: r.d.Pin.Version, PinSize: r.d.Pin.Size}
	r.mu.Lock()
	ownPort := 0
	if r.cmd != nil {
		ownPort = r.port
	}
	r.mu.Unlock()
	for _, p := range r.ports() {
		if v, ok := r.version(ctx, p); ok {
			st.Found, st.Version = true, v
			st.Base = fmt.Sprintf("http://127.0.0.1:%d", p)
			st.TooOld = versionLess(v, MinVersion)
			st.Managed = ownPort == p
			st.Exposed = r.exposed(ctx, p)
			break
		}
	}
	if !st.Found {
		if h, _ := r.envHost(); h != "" && !loopbackOrAny(h) {
			st.NonLoopbackHost = r.d.Getenv("OLLAMA_HOST")
		}
		st.UserInstalled = r.userInstalled()
	}
	bin := r.managedBinary()
	st.Installed = bin != ""
	st.UpdateAvailable = st.Installed && filepath.Base(filepath.Dir(bin)) != "ollama-"+r.d.Pin.Version
	st.CanInstall = r.d.Platform == "ok"
	r.mu.Lock()
	r.cached = st
	r.mu.Unlock()
	return st
}

// HasInstall reports, without probing, whether some Ollama exists here: the
// user's app or CLI, or Commander's managed copy.
func (r *Runtime) HasInstall() bool {
	return r.userInstalled() != "" || r.managedBinary() != ""
}

// Platform is ok, intel or other, without probing anything.
func (r *Runtime) Platform() string { return r.d.Platform }

// Getenv reads the user's session env through the runtime's seam.
func (r *Runtime) Getenv(k string) string { return r.d.Getenv(k) }

// Cached is the last State, without probing.
func (r *Runtime) Cached() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cached
}

// Base is the last known loopback base ("" if none answered).
func (r *Runtime) Base() string { return r.Cached().Base }

func (r *Runtime) exposed(ctx context.Context, port int) []string {
	ifs, err := r.d.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, i := range ifs {
		for _, ip := range i.Addrs {
			if ip.IsLoopback() {
				continue
			}
			host := ip.String()
			if ip.To4() == nil && ip.IsLinkLocalUnicast() {
				host += "%" + i.Name
			}
			addr := net.JoinHostPort(host, strconv.Itoa(port))
			dctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			c, err := r.d.Dial(dctx, "tcp", addr)
			cancel()
			if err == nil {
				c.Close()
				out = append(out, addr)
			}
		}
	}
	return out
}

func (r *Runtime) userInstalled() string {
	for _, root := range r.d.AppsRoots {
		if fi, err := os.Stat(filepath.Join(root, "Ollama.app")); err == nil && fi.IsDir() {
			return "app"
		}
	}
	if p, err := r.d.LookPath("ollama"); err == nil && p != "" && !strings.HasPrefix(p, filepath.Join(r.d.ManagedDir, "runtime")) {
		return "cli"
	}
	return ""
}

// managedBinary is the installed managed ollama: the pinned version if
// present, else the newest installed one ("" if none).
func (r *Runtime) managedBinary() string {
	root := filepath.Join(r.d.ManagedDir, "runtime")
	exact := filepath.Join(root, "ollama-"+r.d.Pin.Version, "ollama")
	if isFile(exact) {
		return exact
	}
	entries, _ := os.ReadDir(root)
	var vers []string
	for _, e := range entries {
		if v, ok := strings.CutPrefix(e.Name(), "ollama-"); ok && e.IsDir() && isFile(filepath.Join(root, e.Name(), "ollama")) {
			vers = append(vers, v)
		}
	}
	if len(vers) == 0 {
		return ""
	}
	sort.Slice(vers, func(i, j int) bool { return versionLess(vers[j], vers[i]) })
	return filepath.Join(root, "ollama-"+vers[0], "ollama")
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// Ensure returns a loopback base for a running Ollama, starting one if it
// may: Commander's own managed runtime always starts; the user's own Ollama
// starts only with allowStart (the caller asked the user, or they said not to
// ask). The managed runtime never starts while the user has their own.
func (r *Runtime) Ensure(ctx context.Context, allowStart bool) (string, error) {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	// Fast path: the last probe found a usable Ollama and that address still
	// answers. The full probe (session env, every port, network dials for
	// the exposure warning) is for the UI and for when this fails.
	if c := r.Cached(); c.Found && !c.TooOld && c.Base != "" {
		if p, err := strconv.Atoi(c.Base[strings.LastIndex(c.Base, ":")+1:]); err == nil {
			if _, ok := r.version(ctx, p); ok {
				return c.Base, nil
			}
		}
	}
	st := r.State(ctx)
	switch {
	case st.Found && st.TooOld:
		return "", ErrTooOld
	case st.Found:
		return st.Base, nil
	case st.NonLoopbackHost != "":
		return "", ErrNonLoopback
	case st.UserInstalled != "":
		if !allowStart {
			return "", ErrNeedsStart
		}
		return r.startUser(ctx)
	case st.Installed:
		return r.startChild(ctx, r.managedBinary())
	}
	return "", ErrNotInstalled
}

// StartUser starts the user's own Ollama: the app through the OS (never
// stopped by Commander), or the CLI as Commander's loopback child.
func (r *Runtime) StartUser(ctx context.Context) (string, error) {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	return r.startUser(ctx)
}

func (r *Runtime) startUser(ctx context.Context) (string, error) {
	switch r.userInstalled() {
	case "app":
		if err := r.d.Open("Ollama"); err != nil {
			return "", fmt.Errorf("start Ollama: %w", err)
		}
		deadline := time.Now().Add(r.d.StartWait)
		for time.Now().Before(deadline) {
			if st := r.State(ctx); st.Found {
				if st.TooOld {
					return "", ErrTooOld
				}
				return st.Base, nil
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
		return "", fmt.Errorf("Ollama didn't answer within %s", r.d.StartWait)
	case "cli":
		p, _ := r.d.LookPath("ollama")
		return r.startChild(ctx, p)
	}
	return "", ErrNotInstalled
}

func (r *Runtime) pickManagedPort() (int, error) {
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", r.d.ManagedPort)); err == nil {
		ln.Close()
		return r.d.ManagedPort, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

type pidRecord struct {
	PID int    `json:"pid"`
	Exe string `json:"exe"`
}

// startChild runs `<bin> serve` on 127.0.0.1 in its own process group.
func (r *Runtime) startChild(ctx context.Context, bin string) (string, error) {
	r.mu.Lock()
	if r.cmd != nil {
		select {
		case <-r.done:
			// It died on its own: forget it and start again.
			r.cmd, r.done = nil, nil
		default:
			r.mu.Unlock()
			return fmt.Sprintf("http://127.0.0.1:%d", r.port), nil
		}
	}
	r.mu.Unlock()
	port, err := r.pickManagedPort()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(bin, "serve")
	cmd.Env = append(os.Environ(), fmt.Sprintf("OLLAMA_HOST=127.0.0.1:%d", port), "OLLAMA_NUM_PARALLEL=1")
	setGroup(cmd)
	// The server's own log, kept (fresh each start) so a pull or load that
	// went to Commander's child can be traced: ~/.local/state/commander/ollama.log.
	_ = os.MkdirAll(r.d.StateDir, 0o700)
	logf, _ := os.OpenFile(filepath.Join(r.d.StateDir, "ollama.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if logf != nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			logf.Close()
		}
		return "", fmt.Errorf("start %s: %w", bin, err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		if logf != nil {
			logf.Close()
		}
		close(done)
	}()
	r.mu.Lock()
	r.cmd, r.done, r.port = cmd, done, port
	r.mu.Unlock()
	_ = os.MkdirAll(r.d.StateDir, 0o700)
	rec, _ := json.Marshal(pidRecord{PID: cmd.Process.Pid, Exe: bin})
	_ = os.WriteFile(r.pidPath(), rec, 0o600)
	_ = os.WriteFile(r.portPath(), []byte(strconv.Itoa(port)), 0o600)
	deadline := time.Now().Add(r.d.StartWait)
	for time.Now().Before(deadline) {
		if _, ok := r.version(ctx, port); ok {
			r.State(ctx)
			return fmt.Sprintf("http://127.0.0.1:%d", port), nil
		}
		select {
		case <-done:
			r.Stop()
			return "", fmt.Errorf("%s exited before answering", filepath.Base(bin))
		case <-ctx.Done():
			r.Stop()
			return "", ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	r.Stop()
	return "", fmt.Errorf("Ollama didn't answer within %s", r.d.StartWait)
}

// Stop ends the child this runtime started (SIGTERM to its group, SIGKILL
// after 2 s). A user's app, or a server it didn't start, is never touched.
func (r *Runtime) Stop() {
	r.mu.Lock()
	cmd, done := r.cmd, r.done
	r.cmd, r.done = nil, nil
	r.mu.Unlock()
	if cmd == nil {
		return
	}
	terminateGroup(cmd.Process.Pid)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		killGroup(cmd.Process.Pid)
		<-done
	}
	killGroup(cmd.Process.Pid) // stragglers (runners) left in the group
	_ = os.Remove(r.pidPath())
}

// ReapStale ends a child a previous Commander run left behind (a crash), if
// the recorded pid is still that child; the pidfile is removed either way.
// Such a process is never adopted as the user's own Ollama.
func (r *Runtime) ReapStale() {
	b, err := os.ReadFile(r.pidPath())
	if err != nil {
		return
	}
	_ = os.Remove(r.pidPath())
	var rec pidRecord
	if json.Unmarshal(b, &rec) != nil || rec.PID <= 0 || rec.Exe == "" {
		return
	}
	if !commandIs(rec.PID, rec.Exe) {
		return
	}
	terminateGroup(rec.PID)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && processAlive(rec.PID) {
		time.Sleep(50 * time.Millisecond)
	}
	killGroup(rec.PID)
}

// Install downloads, verifies and unpacks the pinned runtime, then removes
// any older managed version.
func (r *Runtime) Install(ctx context.Context, emit func(Progress)) (err error) {
	// Download, verify and unpack without startMu: starting Ollama for a
	// session or a check must not wait minutes for this. The lock is taken
	// only to swap the files (below). One install at a time is the App's job.
	switch r.d.Platform {
	case "intel":
		return ErrIntel
	case "other":
		return ErrUnsupported
	}
	if emit == nil {
		emit = func(Progress) {}
	}
	root := filepath.Join(r.d.ManagedDir, "runtime")
	staging := filepath.Join(root, ".staging-ollama-"+r.d.Pin.Version)
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	tgz := filepath.Join(staging, "ollama.tgz")
	emit(Progress{Phase: "download", Total: r.d.Pin.Size, Line: "$ download " + r.d.Pin.URL})
	if err := deps.DownloadVerified(ctx, http.DefaultClient, r.d.Pin.URL, tgz, r.d.Pin.SHA256, r.d.Pin.Size,
		func(done, total int64) { emit(Progress{Phase: "download", Done: done, Total: total}) },
		func(f string, a ...any) { emit(Progress{Phase: "download", Line: fmt.Sprintf(f, a...)}) }); err != nil {
		return err
	}
	emit(Progress{Phase: "extract", Line: "$ extract ollama-darwin.tgz"})
	f, err := os.Open(tgz)
	if err != nil {
		return err
	}
	unpacked := filepath.Join(staging, "unpacked")
	err = deps.UntarGzTo(f, unpacked)
	f.Close()
	if err != nil {
		return err
	}
	if !isFile(filepath.Join(unpacked, "ollama")) {
		return fmt.Errorf("the archive has no ollama binary")
	}
	// A managed Ollama running from the files about to be replaced is
	// stopped first (it loads runners from its own folder) and restarted on
	// the new version afterwards.
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	wasRunning := r.cmd != nil && strings.HasPrefix(r.cmd.Path, root+string(filepath.Separator))
	r.mu.Unlock()
	if wasRunning {
		r.Stop()
	}
	target := filepath.Join(root, "ollama-"+r.d.Pin.Version)
	_ = os.RemoveAll(target)
	if err := os.Rename(unpacked, target); err != nil {
		return err
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "ollama-") && e.Name() != "ollama-"+r.d.Pin.Version {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
	emit(Progress{Phase: "done", Line: "Ollama " + r.d.Pin.Version + " installed"})
	if wasRunning {
		if _, err := r.startChild(ctx, r.managedBinary()); err != nil {
			return fmt.Errorf("installed, but the new version didn't start: %w", err)
		}
	}
	return nil
}

// versionLess compares dotted numeric versions; anything unparsable is
// treated as older than everything.
func versionLess(a, b string) bool {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka {
		return okb
	}
	if !okb {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return out, false
	}
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
