package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const tagsBody = `{"models":[
  {"name":"glm-5.3","model":"glm-5.3","size":0},
  {"name":"gpt-oss:120b","model":"gpt-oss:120b","size":0},
  {"name":"","model":""}
]}`

func TestListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Errorf("path = %s, want /api/tags", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("listing must be anonymous, got Authorization %q", got)
		}
		w.Write([]byte(tagsBody))
	}))
	defer srv.Close()

	ms, err := ListModels(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// The blank-name entry is dropped, so two survive.
	if len(ms) != 2 {
		t.Fatalf("got %d models: %+v", len(ms), ms)
	}
	if ms[0].ID != "glm-5.3" || ms[0].Label != "Ollama · glm-5.3" {
		t.Errorf("first = %+v", ms[0])
	}
	// Colons in a tag survive verbatim: the name is the upstream model name.
	if ms[1].ID != "gpt-oss:120b" {
		t.Errorf("second id = %q, want gpt-oss:120b", ms[1].ID)
	}
}

func TestListModelsTrailingSlashBase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Errorf("path = %s, want /api/tags", r.URL.Path)
		}
		w.Write([]byte(`{"models":[{"name":"glm-5.3"}]}`))
	}))
	defer srv.Close()

	if _, err := ListModels(context.Background(), srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
}

func TestListModelsNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("upstream down"))
	}))
	defer srv.Close()

	_, err := ListModels(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("non-200 must error")
	}
	// The URL belongs in the message: a wrong api_base is the likely cause and
	// the status alone does not reveal it.
	if !strings.Contains(err.Error(), srv.URL) {
		t.Errorf("error must name the URL, got %v", err)
	}
}

func TestListModelsBodyCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[{"name":"` + strings.Repeat("x", 2<<20) + `"}]}`))
	}))
	defer srv.Close()

	// A 2 MB name exceeds the 1 MB read cap, so the decode must fail rather
	// than allocate whatever a wrong api_base decides to return.
	if _, err := ListModels(context.Background(), srv.URL); err == nil {
		t.Fatal("oversized body must error")
	}
}

func TestListModelsCancelledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[]}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListModels(ctx, srv.URL); err == nil {
		t.Fatal("cancelled context must error")
	}
}

func TestVerifyKey(t *testing.T) {
	// Mirrors the live behaviour probed against ollama.com: authorization is
	// checked before the model is looked up, so a bad key is 401 and a good key
	// reaches the missing model and gets 404.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %s, want /api/chat", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	if err := VerifyKey(context.Background(), srv.URL, "good"); err != nil {
		t.Errorf("good key: %v, want nil", err)
	}
	if err := VerifyKey(context.Background(), srv.URL, "bad"); !errors.Is(err, ErrKeyRejected) {
		t.Errorf("bad key: %v, want ErrKeyRejected", err)
	}
	if err := VerifyKey(context.Background(), srv.URL, ""); !errors.Is(err, ErrKeyRejected) {
		t.Errorf("empty key: %v, want ErrKeyRejected", err)
	}
}

func TestVerifyKeyInconclusiveIsNotRejection(t *testing.T) {
	// A bad minute upstream must not be reported as a bad key: refusing to
	// launch over a 500 would be worse than the problem VerifyKey guards.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := VerifyKey(context.Background(), srv.URL, "good"); err != nil {
		t.Errorf("5xx must be inconclusive, got %v", err)
	}

	// Same for a host that does not answer at all.
	srv.Close()
	if err := VerifyKey(context.Background(), srv.URL, "good"); err != nil {
		t.Errorf("transport failure must be inconclusive, got %v", err)
	}
}

// showServer serves testdata fixtures: /api/tags from tags.json and /api/show
// from show-<name>.json (404 if absent). fail names get a 500.
func showServer(t *testing.T, fail map[string]bool, slow map[string]time.Duration) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("model info must be fetched anonymously")
		}
		switch r.URL.Path {
		case "/api/tags":
			b, _ := os.ReadFile("testdata/tags.json")
			w.Write(b)
		case "/api/show":
			var req struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			if d, ok := slow[req.Model]; ok {
				time.Sleep(d)
			}
			if fail[req.Model] {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			b, err := os.ReadFile("testdata/show-" + req.Model + ".json")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestListModelsCapabilities(t *testing.T) {
	srv := showServer(t, nil, nil)
	defer srv.Close()
	ms, err := ListModels(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range ms {
		got[m.ID] = strings.Join(m.Capabilities, ",")
	}
	if got["clef:27b"] != "decision,vision" || got["kimi-k3"] != "vision,thinking,completion,tools" {
		t.Errorf("capabilities = %v", got)
	}
}

func TestShowParsesContextAndThinking(t *testing.T) {
	srv := showServer(t, nil, nil)
	defer srv.Close()
	glm, err := Show(context.Background(), srv.URL, "glm-5.3")
	if err != nil {
		t.Fatal(err)
	}
	if glm.ContextLength != 1048576 || strings.Join(glm.ThinkingLevels, ",") != "low,high,max" || glm.ThinkingDefault != "max" {
		t.Errorf("glm-5.3 = %+v", glm)
	}
	if strings.Join(glm.Capabilities, ",") != "completion,thinking,tools" {
		t.Errorf("glm-5.3 capabilities = %v", glm.Capabilities)
	}
	kimi, _ := Show(context.Background(), srv.URL, "kimi-k3")
	if strings.Join(kimi.ThinkingLevels, ",") != "off,low,high,max" {
		t.Errorf("kimi-k3 levels = %v, want false normalised to off", kimi.ThinkingLevels)
	}
	mis, _ := Show(context.Background(), srv.URL, "mistral-large-4")
	if mis.ThinkingLevels != nil || mis.ThinkingDefault != "" || mis.ContextLength != 1048576 {
		t.Errorf("mistral-large-4 = %+v, want no levels", mis)
	}
}

func TestShowAllOmitsFailures(t *testing.T) {
	srv := showServer(t, map[string]bool{"kimi-k3": true}, nil)
	defer srv.Close()
	got := ShowAll(context.Background(), srv.URL, []string{"glm-5.3", "kimi-k3", "mistral-large-4"})
	if _, ok := got["kimi-k3"]; ok {
		t.Error("a failed show must be omitted")
	}
	if got["glm-5.3"].ContextLength != 1048576 || len(got) != 2 {
		t.Errorf("ShowAll = %+v", got)
	}
}

func TestShowAllDeadline(t *testing.T) {
	old := showAllDeadline
	showAllDeadline = 300 * time.Millisecond
	defer func() { showAllDeadline = old }()
	srv := showServer(t, nil, map[string]time.Duration{"kimi-k3": 2 * time.Second})
	defer srv.Close()
	start := time.Now()
	got := ShowAll(context.Background(), srv.URL, []string{"glm-5.3", "kimi-k3"})
	if time.Since(start) > 1500*time.Millisecond {
		t.Errorf("ShowAll took %v, deadline not applied", time.Since(start))
	}
	if _, ok := got["kimi-k3"]; ok {
		t.Error("a call cut off by the deadline must be omitted")
	}
	if _, ok := got["glm-5.3"]; !ok {
		t.Error("results within the deadline must be kept")
	}
}

func TestShowLargeModelInfo(t *testing.T) {
	big := make([]string, 0, 500000)
	for i := 0; i < 500000; i++ {
		big = append(big, "tok"+strings.Repeat("x", 6))
	}
	tokens, _ := json.Marshal(big)
	body := `{"capabilities":["completion","tools"],"model_info":{"llama.context_length":32768,"tokenizer.ggml.tokens":` + string(tokens) + `},"thinking":null}`
	if len(body) < 5<<20 {
		t.Fatalf("fixture only %d bytes, want > 5 MiB", len(body))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	info, err := Show(context.Background(), srv.URL, "local-model")
	if err != nil {
		t.Fatal(err)
	}
	if info.ContextLength != 32768 {
		t.Errorf("context = %d, want 32768", info.ContextLength)
	}
}

func TestShowBodyCapped(t *testing.T) {
	old := maxShowBody
	maxShowBody = 1 << 10
	defer func() { maxShowBody = old }()
	body := `{"model_info":{"x.context_length":8192,"pad":"` + strings.Repeat("a", 4<<10) + `"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	if _, err := Show(context.Background(), srv.URL, "m"); err == nil {
		t.Error("a body over the cap must be an error, not a partial parse")
	}
}
