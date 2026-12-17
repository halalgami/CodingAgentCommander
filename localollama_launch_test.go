package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
)

// stoppedRig: the user's Ollama.app is installed but nothing answers; the
// opener "starts" it by pointing the probe at a live fake daemon.
type stoppedRig struct {
	status  map[string]int    // /api/generate status by model
	body    map[string]string // and body
	waitFor map[string]string // model -> another model whose warm-up must arrive first
	seen    chan string
	a       *App
	opened  int
	mu      sync.Mutex
	gen     []map[string]any
	row     config.Model
	daemon  int
}

func newStoppedRig(t *testing.T) *stoppedRig {
	r := &stoppedRig{status: map[string]int{}, body: map[string]string{}, waitFor: map[string]string{}, seen: make(chan string, 16)}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.40.21"}`)
		case "/api/generate":
			b, _ := io.ReadAll(req.Body)
			var m map[string]any
			json.Unmarshal(b, &m)
			name, _ := m["model"].(string)
			r.mu.Lock()
			r.gen = append(r.gen, m)
			st, bd, wf := r.status[name], r.body[name], r.waitFor[name]
			r.mu.Unlock()
			select {
			case r.seen <- name:
			default:
			}
			if wf != "" {
				deadline := time.After(3 * time.Second)
			wait:
				for {
					r.mu.Lock()
					for _, g := range r.gen {
						if g["model"] == wf {
							r.mu.Unlock()
							break wait
						}
					}
					r.mu.Unlock()
					select {
					case <-deadline:
						w.WriteHeader(599)
						return
					case <-time.After(20 * time.Millisecond):
					}
				}
			}
			if st != 0 {
				w.WriteHeader(st)
				fmt.Fprint(w, bd)
				return
			}
			fmt.Fprint(w, `{"done":true}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(daemon.Close)
	r.daemon = daemon.Listener.Addr().(*net.TCPAddr).Port
	apps := filepath.Join(t.TempDir(), "Applications")
	_ = os.MkdirAll(filepath.Join(apps, "Ollama.app"), 0o755)
	r.row = localRowFor("talk:8b", "session")
	a := localApp(t, r.row)
	a.ctx = context.Background()
	a.emitter = &recEmit{}
	dead := 1 // nothing listens on port 1
	ports := []int{dead}
	d := localollama.Deps{
		Ports: ports, StateDir: filepath.Join(t.TempDir(), "s"), ManagedDir: filepath.Join(t.TempDir(), "m"),
		AppsRoots: []string{apps}, LookPath: func(string) (string, error) { return "", os.ErrNotExist },
		Getenv: func(string) string { return "" },
		Open: func(string) error {
			r.opened++
			ports[0] = r.daemon
			return nil
		},
		Dial: (&net.Dialer{}).DialContext, Interfaces: func() ([]localollama.Iface, error) { return nil, nil },
		HTTP: &http.Client{Timeout: time.Second}, Platform: "ok", StartWait: 3 * time.Second, ManagedPort: 1,
	}
	a.lo.rt = localollama.New(d)
	r.a = a
	return r
}

func isNeedsStart(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "local-needs-start:app")
}

func TestEveryLaunchPathAsksBeforeStartingOllama(t *testing.T) {
	r := newStoppedRig(t)
	a := r.a
	if _, err := a.launchWith(t.TempDir(), r.row.ID, false, true, nil, "", false); !isNeedsStart(err) {
		t.Errorf("launch (skipCheck) err = %v", err)
	}
	if _, err := a.launchWith(t.TempDir(), r.row.ID, false, false, nil, "", false); !isNeedsStart(err) {
		t.Errorf("launch err = %v", err)
	}
	a.sessions = map[string]*sessionRec{"@1": {Name: "old", Cwd: t.TempDir(), Model: "claude-opus-5-5"}}
	if _, err := a.SwapModel("@1", r.row.ID, true); !isNeedsStart(err) {
		t.Errorf("swap err = %v", err)
	}
	if a.sessions["@1"] == nil {
		t.Error("swap killed the old session before asking")
	}
	if _, err := a.startSession(t.TempDir(), r.row, nil, ""); !isNeedsStart(err) {
		t.Errorf("startSession err = %v", err)
	}
	if _, err := a.helperEnv(r.row); !isNeedsStart(err) {
		t.Errorf("helperEnv err = %v", err)
	}
	if r.opened != 0 {
		t.Fatal("Ollama was started without asking")
	}
}

func TestStartLocalOllamaRemembers(t *testing.T) {
	r := newStoppedRig(t)
	if err := r.a.StartLocalOllama(true); err != nil {
		t.Fatal(err)
	}
	if r.opened != 1 || !r.a.cfg.Local.StartWithoutAsking {
		t.Fatalf("opened=%d setting=%v", r.opened, r.a.cfg.Local.StartWithoutAsking)
	}
	c, err := config.Load(r.a.configPath)
	if err != nil || !c.Local.StartWithoutAsking {
		t.Fatalf("not saved: %+v %v", c.Local, err)
	}
	if s := r.a.LocalSettings(); !s.StartWithoutAsking {
		t.Fatal("LocalSettings didn't report it")
	}
	if err := r.a.SetLocalSettings(LocalSettingsView{StartWithoutAsking: false}); err != nil || r.a.cfg.Local.StartWithoutAsking {
		t.Fatal("couldn't turn asking back on")
	}
}

func TestStartsSilentlyWhenTold(t *testing.T) {
	r := newStoppedRig(t)
	r.a.cfg.Local.StartWithoutAsking = true
	if err := r.a.ensureLocal(r.row); err != nil {
		t.Fatal(err)
	}
	if r.opened != 1 {
		t.Fatalf("opened %d", r.opened)
	}
}

func TestWarmLocalLoadsAtTheInstalledContext(t *testing.T) {
	r := newStoppedRig(t)
	r.a.cfg.Local.StartWithoutAsking = true
	if err := r.a.ensureLocal(r.row); err != nil {
		t.Fatal(err)
	}
	if err := r.a.warmLocal(r.row); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.gen) != 1 {
		t.Fatalf("generate calls = %v", r.gen)
	}
	g := r.gen[0]
	opts, _ := g["options"].(map[string]any)
	if g["model"] != "talk:8b" || g["keep_alive"] != "15m" || opts["num_ctx"] != float64(65536) {
		t.Fatalf("warm-up body = %v", g)
	}
	if !r.a.emitter.(*recEmit).has("local:loading") {
		t.Fatal("no loading event for the pending card")
	}
}

type countD struct{ n int }

func (c *countD) Describe(context.Context, config.Model, string, string) (string, error) {
	c.n++
	return "seen", nil
}

func TestLocalAwareDescriber(t *testing.T) {
	r := newStoppedRig(t)
	inner := &countD{}
	d := localAwareDescriber{inner: inner, a: r.a}
	helper := localRowFor("eyes:4b", "helper")
	_, err := d.Describe(context.Background(), helper, "image/png", "x")
	var why interface{ NoticeMessage() string }
	if err == nil || !asNotice(err, &why) || !strings.Contains(why.NoticeMessage(), "Ollama isn't running") {
		t.Fatalf("err = %v", err)
	}
	if inner.n != 0 || r.opened != 0 {
		t.Fatalf("inner=%d opened=%d", inner.n, r.opened)
	}
	cloud := config.Model{ID: "ollama-kimi-k3", Provider: config.ProviderOllama}
	if out, err := d.Describe(context.Background(), cloud, "image/png", "x"); err != nil || out != "seen" || inner.n != 1 {
		t.Fatalf("cloud helper: %q %v", out, err)
	}
}

// Review 9: the warm-up reads Ollama's answer and says what went wrong.
func TestWarmLocalErrors(t *testing.T) {
	r := newStoppedRig(t)
	r.a.cfg.Local.StartWithoutAsking = true
	if err := r.a.ensureLocal(r.row); err != nil {
		t.Fatal(err)
	}
	r.status["talk:8b"], r.body["talk:8b"] = 404, `{"error":"model 'talk:8b' not found"}`
	if err := r.a.warmLocal(r.row); err == nil || !strings.Contains(err.Error(), "no longer on this Mac") {
		t.Errorf("404: %v", err)
	}
	r.status["talk:8b"], r.body["talk:8b"] = 500, `{"error":"model requires more system memory (18.2 GiB) than is available (12.0 GiB)"}`
	if err := r.a.warmLocal(r.row); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Errorf("500: %v", err)
	}
	r.status["talk:8b"] = 0
	if err := r.a.warmLocal(r.row); err != nil {
		t.Errorf("ok: %v", err)
	}
}

// Review 9: the profile's local helper warms alongside the session model,
// not after it.
func TestHelperWarmsInParallel(t *testing.T) {
	r := newStoppedRig(t)
	r.a.cfg.Local.StartWithoutAsking = true
	helper := localRowFor("eyes:4b", "helper")
	r.a.cfg.Models = append(r.a.cfg.Models, helper)
	r.a.cfg.Profiles = []config.Profile{{ID: "p", Name: "P", ImageText: config.WhereMac, PDF: config.WhereMac,
		ImageHelper: config.Helper{Provider: config.HelperLocal, Model: helper.ID}}}
	r.waitFor["talk:8b"] = "eyes:4b" // the session warm-up answers only once the helper's has arrived
	// launchWith's order: the helper warm-up starts, then the session's
	// (inside checkRouted) blocks. Run exactly that sequence.
	r.a.warmProfileHelper(r.row, "p")
	if err := r.a.ensureLocal(r.row); err != nil {
		t.Fatal(err)
	}
	if err := r.a.warmLocal(r.row); err != nil {
		t.Fatalf("session warm-up never saw the helper's start: %v", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for _, g := range r.gen {
		names = append(names, fmt.Sprint(g["model"]))
	}
	if len(names) < 2 || names[0] == "talk:8b" && names[1] != "eyes:4b" {
		t.Fatalf("warm-ups = %v", names)
	}
	for _, g := range r.gen {
		if g["model"] == "talk:8b" {
			return
		}
	}
	t.Fatalf("no session warm-up: %v", names)
}
