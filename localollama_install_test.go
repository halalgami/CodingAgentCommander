package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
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

type recEmit struct {
	mu   sync.Mutex
	evts []string
	data []any
}

func (r *recEmit) Emit(event string, data ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evts = append(r.evts, event)
	if len(data) > 0 {
		r.data = append(r.data, data[0])
	} else {
		r.data = append(r.data, nil)
	}
}

func (r *recEmit) wait(t *testing.T, prefix string) (string, any) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		for i, e := range r.evts {
			if strings.HasPrefix(e, prefix) && (strings.HasSuffix(e, ":done") || strings.HasSuffix(e, ":error")) {
				ev, d := e, r.data[i]
				r.mu.Unlock()
				return ev, d
			}
		}
		r.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no terminal %s event; got %v", prefix, r.evts)
	return "", nil
}

func (r *recEmit) waitFor(t *testing.T, e string) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if r.has(e) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func (r *recEmit) has(e string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.evts {
		if x == e {
			return true
		}
	}
	return false
}

func ggufHeader() []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	kv := [][2]any{{"general.architecture", "phi2"}, {"phi2.block_count", uint32(24)}, {"phi2.attention.head_count", uint32(32)},
		{"phi2.attention.head_count_kv", uint32(32)}, {"phi2.embedding_length", uint32(2048)}, {"phi2.context_length", uint32(2048)}}
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0))
	w(uint64(len(kv)))
	for _, e := range kv {
		str(e[0].(string))
		switch v := e[1].(type) {
		case string:
			w(uint32(8))
			str(v)
		case uint32:
			w(uint32(4))
			w(v)
		}
	}
	return b.Bytes()
}

// installRig: a fake local Ollama (real captured pull stream) and a fake
// registry, wired into an App.
func installRig(t *testing.T) (*App, *recEmit) {
	t.Helper()
	stream, _ := os.ReadFile("internal/localollama/testdata/pull-library.ndjson")
	return installRigStream(t, stream)
}

// installRigStream is installRig with the pull stream given.
func installRigStream(t *testing.T, stream []byte) (*App, *recEmit) {
	t.Helper()
	manifest, _ := os.ReadFile("internal/localollama/testdata/manifest-library.json")
	var mu sync.Mutex
	var pulled bool
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.40.21"}`)
		case "/api/tags":
			mu.Lock()
			defer mu.Unlock()
			if pulled {
				fmt.Fprint(w, `{"models":[{"name":"moondream:latest"}]}`)
			} else {
				fmt.Fprint(w, `{"models":[]}`)
			}
		case "/api/pull":
			for _, l := range strings.Split(strings.TrimSpace(string(stream)), "\n") {
				fmt.Fprintln(w, l)
			}
			mu.Lock()
			pulled = true
			mu.Unlock()
		case "/api/delete":
			mu.Lock()
			pulled = false
			mu.Unlock()
		case "/api/show":
			fmt.Fprint(w, `{"capabilities":["completion","vision"],"model_info":{"general.architecture":"phi2","phi2.block_count":24,"phi2.attention.head_count":32,"phi2.attention.head_count_kv":32,"phi2.embedding_length":2048,"phi2.context_length":2048}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(daemon.Close)
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/library/moondream/manifests/latest":
			w.Write(manifest)
		case strings.HasPrefix(r.URL.Path, "/v2/library/moondream/blobs/"):
			w.Write(ggufHeader())
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(reg.Close)
	a := localApp(t)
	em := &recEmit{}
	a.emitter = em
	a.ctx = context.Background()
	d := localollama.Deps{
		Ports: []int{daemon.Listener.Addr().(*net.TCPAddr).Port}, StateDir: filepath.Join(t.TempDir(), "s"),
		ManagedDir: filepath.Join(t.TempDir(), "m"), LookPath: func(string) (string, error) { return "", os.ErrNotExist },
		Getenv: func(string) string { return "" }, Open: func(string) error { return os.ErrPermission },
		Dial: (&net.Dialer{}).DialContext, Interfaces: func() ([]localollama.Iface, error) { return nil, nil },
		HTTP: &http.Client{Timeout: 2 * time.Second}, Platform: "ok", StartWait: time.Second, ManagedPort: 1,
	}
	a.lo.rt = localollama.New(d)
	a.lo.src = localollama.Sources{HTTP: reg.Client(), Registry: reg.URL, HF: reg.URL, HFRegistry: reg.URL}
	a.lo.budget = func() int64 { return 30 << 30 }
	a.lo.diskFree = func(string) int64 { return 100 << 30 }
	a.lo.litellmReady = func() bool { return true }
	return a, em
}

func TestInstallLocalModelEndToEnd(t *testing.T) {
	a, em := installRig(t)
	cs, err := a.LocalCandidates("library", "moondream")
	if err != nil || len(cs) != 1 || cs[0].Token == "" || !cs[0].Vision || cs[0].Size != 1738451197 {
		t.Fatalf("candidates = %+v %v", cs, err)
	}
	f, err := a.LocalFit(cs[0].Token, 8192)
	if err != nil || !f.Known || !f.Fits || len(f.Contexts) == 0 {
		t.Fatalf("fit = %+v %v", f, err)
	}
	a.InstallLocalModel(cs[0].Token, 2048)
	if ev, d := em.wait(t, "local-model:"); ev != "local-model:done" {
		t.Fatalf("install ended with %s %v", ev, d)
	}
	if !em.has("local-model:progress") {
		t.Error("no progress events")
	}
	m, ok := a.cfg.Model(config.LocalCatalogID("moondream:latest"))
	if !ok || m.Provider != config.ProviderOllamaLocal || m.Upstream != "ollama_chat/moondream:latest" ||
		m.NumCtx != 2048 || m.LocalSize != 1738451197 || m.LocalChecked || m.LocalSource != "library:moondream:latest" ||
		m.LocalDigest != "sha256:e554c6b9de016673fd2c732e0342967727e9659ca5f853a4947cc96263fa602b" {
		t.Fatalf("row = %+v (%v)", m, ok)
	}
	if a.router != nil {
		t.Fatal("an install touched the shared proxy")
	}
}

func TestInstallLocalModelPreconditions(t *testing.T) {
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.lo.litellmReady = func() bool { return false }
	a.InstallLocalModel(cs[0].Token, 2048)
	if ev, d := em.wait(t, "local-model:"); ev != "local-model:error" || fmt.Sprint(d) != "needs-litellm" {
		t.Fatalf("got %s %v", ev, d)
	}
	a2, em2 := installRig(t)
	a2.InstallLocalModel("no-such-token", 2048)
	if ev, d := em2.wait(t, "local-model:"); ev != "local-model:error" || !strings.Contains(fmt.Sprint(d), "expired") {
		t.Fatalf("got %s %v", ev, d)
	}
	a3, em3 := installRig(t)
	cs3, _ := a3.LocalCandidates("library", "moondream")
	a3.lo.diskFree = func(string) int64 { return 1 << 30 }
	a3.InstallLocalModel(cs3[0].Token, 2048)
	if ev, d := em3.wait(t, "local-model:"); ev != "local-model:error" || !strings.Contains(fmt.Sprint(d), "disk") {
		t.Fatalf("got %s %v", ev, d)
	}
}

func TestLocalModelInstallIsExclusive(t *testing.T) {
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.lo.modelBusy.Store(true)
	a.InstallLocalModel(cs[0].Token, 2048)
	if ev, d := em.wait(t, "local-model:"); ev != "local-model:error" || !strings.Contains(fmt.Sprint(d), "already") {
		t.Fatalf("got %s %v", ev, d)
	}
}

func TestCandidateTokensExpire(t *testing.T) {
	a, _ := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.lo.mu.Lock()
	e := a.lo.cache[cs[0].Token]
	e.at = e.at.Add(-31 * time.Minute)
	a.lo.cache[cs[0].Token] = e
	a.lo.mu.Unlock()
	if _, err := a.LocalFit(cs[0].Token, 8192); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}
