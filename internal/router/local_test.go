package router

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"gopkg.in/yaml.v3"
)

func localModel(base string) config.Model {
	return config.Model{ID: config.LocalCatalogID("qwen-local:8b"), Provider: config.ProviderOllamaLocal,
		Upstream: "ollama_chat/qwen-local:8b", APIBase: base, NumCtx: 65536,
		LocalRoles: []string{"session"}, LocalChecked: true}
}

func cloudModel(base string) config.Model {
	return config.Model{ID: "ollama-glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3",
		APIBase: base, KeyEnv: config.OllamaKeyEnv}
}

func entries(t *testing.T, out []byte) map[string]map[string]any {
	t.Helper()
	var parsed struct {
		ModelList []struct {
			ModelName string         `yaml:"model_name"`
			Params    map[string]any `yaml:"litellm_params"`
		} `yaml:"model_list"`
	}
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatal(err)
	}
	m := map[string]map[string]any{}
	for _, e := range parsed.ModelList {
		m[e.ModelName] = e.Params
	}
	return m
}

func TestGenerateConfigLocalOllama(t *testing.T) {
	out, err := GenerateConfig([]config.Model{localModel("http://127.0.0.1:11500"), cloudModel("https://ollama.com")}, "mk", Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := entries(t, out)
	l := e[config.LocalCatalogID("qwen-local:8b")]
	want := map[string]any{"model": "ollama_chat/qwen-local:8b", "api_base": "http://127.0.0.1:11500",
		"api_key": config.LocalAPIKey, "num_ctx": 65536, "keep_alive": "15m", "timeout": 600, "think": false}
	for k, v := range want {
		if fmt.Sprint(l[k]) != fmt.Sprint(v) {
			t.Errorf("local %s = %v, want %v", k, l[k], v)
		}
	}
	c := e["ollama-glm-5.3"]
	if c["api_key"] != "os.environ/"+ProxyEnvName(config.OllamaKeyEnv) || c["api_base"] != "https://ollama.com" {
		t.Errorf("cloud entry = %v", c)
	}
	for _, k := range []string{"num_ctx", "keep_alive", "timeout"} {
		if _, ok := c[k]; ok {
			t.Errorf("cloud entry gained %s", k)
		}
	}
}

// The Ollama Cloud key reaches the proxy under a name LiteLLM never reads on
// its own: LiteLLM's ollama paths fall back to the OLLAMA_API_KEY env for any
// request without a key, local ones included (D-E8).
func TestProxyEnvNameHidesOllamaKey(t *testing.T) {
	if n := ProxyEnvName(config.OllamaKeyEnv); n == "OLLAMA_API_KEY" || n == "" {
		t.Fatalf("ProxyEnvName(OLLAMA_API_KEY) = %q", n)
	}
	if n := ProxyEnvName("ZEN_KEY"); n != "ZEN_KEY" {
		t.Fatalf("other refs must keep their name, got %q", n)
	}
}

func TestEmptyKeyEnvWritesNoAPIKey(t *testing.T) {
	m := config.Model{ID: "lan", Provider: config.ProviderOpencodeGo, Upstream: "openai/x", APIBase: "http://h"}
	out, _ := GenerateConfig([]config.Model{m}, "mk", Options{})
	if strings.Contains(string(out), "os.environ/\n") || strings.Contains(string(out), "api_key") {
		t.Fatalf("empty KeyEnv wrote an api_key:\n%s", out)
	}
}

func TestModelInfoEnvMixedOllama(t *testing.T) {
	t.Setenv(OllamaAPIBaseEnv, "")
	local, cloud := localModel("http://127.0.0.1:11500"), cloudModel("https://ollama.com")
	// Stable whatever the runtime is doing: the env is part of the proxy's
	// config hash, so a value that followed "running" would restart the
	// shared proxy whenever Ollama started or stopped (review 7). And local
	// model names never go to ollama.com.
	for _, models := range [][]config.Model{{cloud, local}, {local, cloud}, {local}} {
		if got := ModelInfoEnv(models); len(got) != 1 || got[0] != OllamaAPIBaseEnv+"=http://127.0.0.1:11500" {
			t.Errorf("ModelInfoEnv(%d models) = %q", len(models), got)
		}
	}
	if got := ModelInfoEnv([]config.Model{cloud}); len(got) != 1 || got[0] != OllamaAPIBaseEnv+"=https://ollama.com" {
		t.Errorf("cloud only = %q", got)
	}
}

type recorder struct {
	mu   sync.Mutex
	reqs []string
}

func (r *recorder) server(t *testing.T, reply func(w http.ResponseWriter, path string, body []byte)) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var hdr strings.Builder
		for k, v := range req.Header {
			hdr.WriteString(k + ": " + strings.Join(v, ",") + "\n")
		}
		r.mu.Lock()
		r.reqs = append(r.reqs, req.URL.Path+"\n"+hdr.String()+string(body))
		r.mu.Unlock()
		reply(w, req.URL.Path, body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (r *recorder) all() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.reqs, "\n---\n")
}

func fakeOllama(w http.ResponseWriter, path string, _ []byte) {
	w.Header().Set("Content-Type", "application/json")
	switch path {
	case "/api/show":
		fmt.Fprint(w, `{"model_info":{"general.architecture":"qwen","qwen.context_length":65536},"template":"{{ .Tools }}"}`)
	case "/api/chat":
		fmt.Fprint(w, `{"model":"m","created_at":"2026-12-13T00:00:00Z","message":{"role":"assistant","content":"hello"},"done":true,"done_reason":"stop","prompt_eval_count":5,"eval_count":1}`)
	default:
		w.WriteHeader(404)
	}
}

// TestLocalEntryNeverCarriesCloudKey runs the real LiteLLM (Commander's venv)
// with a local entry and a cloud entry, each pointed at a recording fake, and
// the cloud key in the proxy env exactly as routerConfigAndEnv puts it there.
// No request to the local fake may carry the cloud key, and no request to the
// cloud fake may name the local model.
func TestLocalEntryNeverCarriesCloudKey(t *testing.T) {
	home, _ := os.UserHomeDir()
	bin := filepath.Join(home, "Library", "Application Support", "Commander", "runtime", "venv", "bin", "litellm")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("Commander LiteLLM venv not installed")
	}
	const sentinel = "sentinel-cloud-key-5f1e"
	var lrec, crec recorder
	local := lrec.server(t, fakeOllama)
	cloud := crec.server(t, fakeOllama)
	models := []config.Model{localModel(local.URL), cloudModel(cloud.URL)}
	yml, err := GenerateConfig(models, "sk-test", Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "litellm.yaml")
	if err := os.WriteFile(cfgPath, yml, 0o600); err != nil {
		t.Fatal(err)
	}
	// The real hook goes next to the yaml, exactly as ensureRouter writes it.
	if err := os.WriteFile(filepath.Join(dir, HookFile), HookSource(), 0o644); err != nil {
		t.Fatal(err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(bin, "--config", cfgPath, "--host", "127.0.0.1", "--port", fmt.Sprint(port))
	cmd.Dir = dir
	env := append(os.Environ(), "LITELLM_LOCAL_MODEL_COST_MAP=True", ProxyEnvName(config.OllamaKeyEnv)+"="+sentinel)
	env = append(env, ModelInfoEnv(models)...)
	cmd.Env = env
	logf, _ := os.Create(filepath.Join(dir, "log"))
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(120 * time.Second)
	for {
		if r, err := http.Get(base + "/health/liveliness"); err == nil && r.StatusCode == 200 {
			r.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			b, _ := os.ReadFile(filepath.Join(dir, "log"))
			t.Fatalf("litellm not healthy:\n%s", b)
		}
		time.Sleep(300 * time.Millisecond)
	}
	for _, id := range []string{models[0].ID, models[1].ID} {
		body, _ := json.Marshal(map[string]any{"model": id, "max_tokens": 16,
			"messages": []map[string]any{{"role": "user", "content": "hi"}}})
		req, _ := http.NewRequest("POST", base+"/v1/messages", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer sk-test")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		rb, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", id, resp.StatusCode, rb)
		}
	}
	if !strings.Contains(lrec.all(), "/api/chat") || !strings.Contains(crec.all(), "/api/chat") {
		t.Fatalf("requests did not reach both fakes:\nlocal:\n%s\ncloud:\n%s", lrec.all(), crec.all())
	}
	if strings.Contains(lrec.all(), sentinel) {
		t.Errorf("the cloud key reached the local server:\n%s", lrec.all())
	}
	if strings.Contains(crec.all(), "qwen-local") {
		t.Errorf("the local model name reached the cloud server:\n%s", crec.all())
	}
	if !strings.Contains(crec.all(), sentinel) {
		t.Errorf("the cloud request lost its key:\n%s", crec.all())
	}
}
