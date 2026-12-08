package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/capability"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/extract"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
)

type capX struct{}

func (capX) OCRImage(b []byte) (string, error) { return "", nil }
func (capX) PDFText(b []byte, n int) (extract.Result, error) {
	return extract.Result{Text: "p", Pages: 1}, nil
}
func (capX) Flatten(b []byte) ([]byte, bool, error) { return nil, false, nil }

type capD struct {
	mu    sync.Mutex
	err   error
	calls []string
}

func (d *capD) Describe(_ context.Context, h config.Model, mt, data string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, h.ID)
	if d.err != nil {
		return "", d.err
	}
	return "described", nil
}

type capS struct {
	res   []capability.SearchResult
	err   error
	query string
}

func (s *capS) Search(_ context.Context, q string, allow, block []string) ([]capability.SearchResult, error) {
	s.query = q
	return s.res, s.err
}

var capCatalog = []config.Model{
	{ID: "bedrock-us-amazon-ergo-1-0", Label: "Bedrock · Ergo", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
	{ID: "bedrock-qwen-qwen3-vl-235b-a22b", Label: "Bedrock · Qwen3-VL", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b", Capabilities: []string{"vision"}},
	{ID: "ollama-glm-5.3", Label: "Ollama · glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3", ThinkingLevels: []string{"low", "high", "max"}},
	{ID: "ollama-kimi-k3", Label: "Ollama · kimi-k3", Provider: config.ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"vision"}},
}

func capApp(t *testing.T, d *capD, s *capS) (*App, *httptest.Server, *fakeEmitter) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.cfg = config.Config{Models: capCatalog}
	em := &fakeEmitter{}
	a.emitter = em
	a.capInit(capability.NewService(capX{}, d))
	a.caps.searcherFor = func(e profile.Effective) (capability.Searcher, string, string) {
		if s == nil {
			return nil, "", "no searcher"
		}
		return s, "Fake search", ""
	}
	mux := http.NewServeMux()
	a.capRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return a, srv, em
}

func blocksReq(t *testing.T, srv *httptest.Server, token, tag, model string) (*http.Response, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"tag": tag, "model": model, "blocks": []any{map[string]any{
		"kind": "image", "mediaType": "image/png", "sourceType": "base64", "data": base64.StdEncoding.EncodeToString([]byte("img-" + tag)),
	}}})
	hreq, _ := http.NewRequest(http.MethodPost, srv.URL+"/capability/blocks", bytes.NewReader(body))
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(hreq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func replacementText(out map[string]any) string {
	rs, _ := out["replacements"].([]any)
	if len(rs) == 0 {
		return ""
	}
	return rs[0].(map[string]any)["text"].(string)
}

func TestCapBlocksRequiresToken(t *testing.T) {
	_, srv, _ := capApp(t, &capD{}, nil)
	resp, _ := blocksReq(t, srv, "wrong", "t1", "ollama-glm-5.3")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func TestCapBlocksUsesSessionProfile(t *testing.T) {
	d := &capD{}
	a, srv, _ := capApp(t, d, nil)
	a.registerCapSession("t1", "aws-only", "bedrock-us-amazon-ergo-1-0")
	resp, out := blocksReq(t, srv, a.caps.token, "t1", "bedrock-us-amazon-ergo-1-0")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if got := replacementText(out); !strings.HasPrefix(got, "[This model can't see images. Bedrock · Qwen3-VL (AWS) described the user's image:]") || len(d.calls) != 1 {
		t.Errorf("%q calls %v", got, d.calls)
	}
}

func TestUnknownTagUsesDefaultWithGuard(t *testing.T) {
	d := &capD{}
	a, srv, _ := capApp(t, d, nil)
	a.cfg.DefaultProfile = "open"
	a.cfg.Profiles = []config.Profile{{ID: "open", Name: "Open", ImageText: config.WhereMac, PDF: config.WhereMac,
		ImageHelper: config.Helper{Provider: config.ProviderOllama}, Search: config.SearchOllama, AWSGuard: false}}
	_, out := blocksReq(t, srv, a.caps.token, "never-seen", "bedrock-us-amazon-ergo-1-0")
	if got := replacementText(out); !strings.Contains(got, "blocked by the AWS guard in profile Open") || len(d.calls) != 0 {
		t.Errorf("%q calls %v", got, d.calls)
	}
}

func searchReq(t *testing.T, srv *httptest.Server, key, tag, model string, stream bool) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"model": "commander-websearch", "stream": stream, "max_tokens": 100,
		"tools":    []any{map[string]any{"type": "web_search_20250305", "name": "web_search"}},
		"messages": []any{map[string]any{"role": "user", "content": "Perform a web search for the query: secretquery123"}},
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/capability/anthropic/v1/messages", bytes.NewReader(body))
	req.Header.Set("x-api-key", key)
	req.Header.Set("X-Commander-Tag", tag)
	req.Header.Set("X-Commander-Model", model)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestCapAnthropicSearchJSON(t *testing.T) {
	s := &capS{res: []capability.SearchResult{{Title: "One", URL: "https://one.example", Snippet: "s"}}}
	a, srv, _ := capApp(t, &capD{}, s)
	a.registerCapSession("t1", "ollama-first", "ollama-glm-5.3")
	resp := searchReq(t, srv, a.caps.token, "t1", "ollama-glm-5.3", false)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	content, _ := out["content"].([]any)
	if resp.StatusCode != 200 || len(content) != 3 || content[1].(map[string]any)["type"] != "web_search_tool_result" || s.query != "secretquery123" {
		t.Errorf("status %d content %v query %q", resp.StatusCode, content, s.query)
	}
	if out["model"] != "ollama-glm-5.3" {
		t.Errorf("model %v", out["model"])
	}
}

func TestCapAnthropicSearchSSE(t *testing.T) {
	s := &capS{res: []capability.SearchResult{{Title: "One", URL: "https://one.example"}}}
	a, srv, _ := capApp(t, &capD{}, s)
	a.registerCapSession("t1", "ollama-first", "ollama-glm-5.3")
	resp := searchReq(t, srv, a.caps.token, "t1", "ollama-glm-5.3", true)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || !strings.Contains(string(b), "event: message_stop") ||
		!strings.Contains(string(b), "web_search_tool_result") {
		t.Errorf("ct %q body %s", resp.Header.Get("Content-Type"), b)
	}
}

func TestCapAnthropicGuardNote(t *testing.T) {
	s := &capS{}
	a, srv, _ := capApp(t, &capD{}, s)
	a.registerCapSession("t1", "ollama-first", "bedrock-us-amazon-ergo-1-0")
	resp := searchReq(t, srv, a.caps.token, "t1", "bedrock-us-amazon-ergo-1-0", false)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "blocked by the AWS guard in profile Ollama Cloud first") || s.query != "" {
		t.Errorf("%s (searched %q)", b, s.query)
	}
}

func TestCapAnthropicRequiresKey(t *testing.T) {
	_, srv, _ := capApp(t, &capD{}, &capS{})
	resp := searchReq(t, srv, "nope", "t1", "ollama-glm-5.3", false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func TestNoticeOncePerSessionKind(t *testing.T) {
	a, srv, em := capApp(t, &capD{err: errors.New("quota")}, nil)
	a.registerCapSession("t1", "ollama-first", "ollama-glm-5.3")
	blocksReq(t, srv, a.caps.token, "t1", "ollama-glm-5.3")
	// A different image, so the cache doesn't hide the second failure.
	body, _ := json.Marshal(map[string]any{"tag": "t1", "model": "ollama-glm-5.3", "blocks": []any{map[string]any{
		"kind": "image", "mediaType": "image/png", "sourceType": "base64", "data": base64.StdEncoding.EncodeToString([]byte("other")),
	}}})
	hreq, _ := http.NewRequest(http.MethodPost, srv.URL+"/capability/blocks", bytes.NewReader(body))
	hreq.Header.Set("Authorization", "Bearer "+a.caps.token)
	r, _ := http.DefaultClient.Do(hreq)
	r.Body.Close()
	n := 0
	for _, e := range em.events {
		if e == "capability:notice" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("notices %d (%v)", n, em.events)
	}
}

func TestRegistryRebuiltFromWinstate(t *testing.T) {
	a, _, _ := capApp(t, &capD{}, nil)
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	_ = a.windows.Set("@1", winstate.Record{Model: "bedrock-us-amazon-ergo-1-0", Tag: "t9", Profile: "aws-only"})
	_ = a.windows.Set("@2", winstate.Record{Model: "opus", Tag: "t8"}) // native: no profile
	a.rebuildCapRegistry()
	if got := a.capSession("t9"); got == nil || got.Profile != "aws-only" || got.Model != "bedrock-us-amazon-ergo-1-0" {
		t.Errorf("t9: %+v", got)
	}
	if a.capSession("t8") != nil {
		t.Error("native window registered")
	}
}

func TestCapSessionsFileReasoning(t *testing.T) {
	a, _, _ := capApp(t, &capD{}, nil)
	a.cfg.Profiles = []config.Profile{{ID: "think", Name: "Think", Reasoning: config.ReasoningFollow, AWSGuard: true}}
	a.registerCapSession("t1", "think", "ollama-glm-5.3")
	a.registerCapSession("t2", "ollama-first", "ollama-glm-5.3")
	p := a.capSessionsPath()
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat %v %v", fi, err)
	}
	var got map[string]map[string]string
	b, _ := os.ReadFile(p)
	_ = json.Unmarshal(b, &got)
	if got["t1"]["reasoning"] != "follow" || got["t2"]["reasoning"] != "off" {
		t.Errorf("%s", b)
	}
	a.unregisterCapSession("t1")
	b, _ = os.ReadFile(p)
	if strings.Contains(string(b), "t1") {
		t.Errorf("t1 not removed: %s", b)
	}
}

func TestCapLogHasNoContent(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s := &capS{res: []capability.SearchResult{{Title: "secrettitle", URL: "https://x.example", Snippet: "secretsnippet"}}}
	a, srv, _ := capApp(t, &capD{}, s)
	a.registerCapSession("t1", "ollama-first", "ollama-glm-5.3")
	searchReq(t, srv, a.caps.token, "t1", "ollama-glm-5.3", false).Body.Close()
	blocksReq(t, srv, a.caps.token, "t1", "ollama-glm-5.3")
	out := buf.String()
	if !strings.Contains(out, "capability: tag=t1 kind=search") || !strings.Contains(out, "capability: tag=t1 kind=image") {
		t.Errorf("log lines missing: %q", out)
	}
	for _, secret := range []string{"secretquery123", "secrettitle", "secretsnippet", "img-t1"} {
		if strings.Contains(out, secret) {
			t.Errorf("log contains %q: %q", secret, out)
		}
	}
}

func TestRouterEnvCarriesCapability(t *testing.T) {
	a, _, _ := capApp(t, &capD{}, nil)
	a.cfg = config.Config{}
	a.wsPort = 4321
	yml, env, _, err := a.routerConfigAndEnv()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	for _, want := range []string{
		"COMMANDER_CAPABILITY_URL=http://127.0.0.1:4321",
		"COMMANDER_CAPABILITY_TOKEN=" + a.caps.token,
		"COMMANDER_SESSIONS_FILE=" + a.capSessionsPath(),
		"COMMANDER_NATIVE_MEDIA=",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q", want)
		}
	}
	if !strings.Contains(string(yml), "commander-websearch") {
		t.Errorf("yaml has no websearch entry:\n%s", yml)
	}
}

// The token never travels in a URL (query strings end up in logs).
func TestCapBlocksRefusesQueryToken(t *testing.T) {
	a, srv, _ := capApp(t, &capD{}, nil)
	resp, err := http.Post(srv.URL+"/capability/blocks?token="+a.caps.token, "application/json", strings.NewReader(`{"blocks":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status %d", resp.StatusCode)
	}
}

// Tests must never touch the real ~/.local/state/commander (review #1: a test
// run reset live sessions' reasoning file).
func TestCapSessionsPathIsolatedInTests(t *testing.T) {
	home, _ := os.UserHomeDir()
	a := NewApp()
	if strings.HasPrefix(a.capSessionsPath(), filepath.Join(home, ".local", "state")) {
		t.Errorf("tests write the real state dir: %s", a.capSessionsPath())
	}
}

// Review #2a: a running Bedrock session whose model was removed from the
// catalog keeps the guard (the proxy still serves it until restart).
func TestGuardHoldsWhenModelRemoved(t *testing.T) {
	d := &capD{}
	a, srv, _ := capApp(t, d, nil)
	a.registerCapSession("t1", "ollama-first", "bedrock-us-amazon-ergo-1-0")
	var kept []config.Model
	for _, m := range a.cfg.Models {
		if m.ID != "bedrock-us-amazon-ergo-1-0" {
			kept = append(kept, m)
		}
	}
	a.cfg.Models = kept
	_, out := blocksReq(t, srv, a.caps.token, "t1", "bedrock-us-amazon-ergo-1-0")
	if got := replacementText(out); !strings.Contains(got, "blocked by the AWS guard") || len(d.calls) != 0 {
		t.Errorf("%q calls %v", got, d.calls)
	}
}

// Review #2b: a session whose profile was deleted falls back to the default
// with the guard forced on, like an unknown tag.
func TestGuardForcedWhenProfileDeleted(t *testing.T) {
	d := &capD{}
	a, srv, _ := capApp(t, d, nil)
	a.cfg.DefaultProfile = "open"
	a.cfg.Profiles = []config.Profile{{ID: "open", Name: "Open", ImageText: config.WhereMac, PDF: config.WhereMac,
		ImageHelper: config.Helper{Provider: config.ProviderOllama}, Search: config.SearchOllama, AWSGuard: false}}
	a.registerCapSession("t1", "gone", "bedrock-us-amazon-ergo-1-0")
	_, out := blocksReq(t, srv, a.caps.token, "t1", "bedrock-us-amazon-ergo-1-0")
	if got := replacementText(out); !strings.Contains(got, "blocked by the AWS guard") || len(d.calls) != 0 {
		t.Errorf("%q calls %v", got, d.calls)
	}
}
