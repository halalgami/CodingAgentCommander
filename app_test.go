package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/halalgami/CodingAgentCommander/internal/anthropic"
	"github.com/halalgami/CodingAgentCommander/internal/bedrock"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
)

// mediaHandler is the seam main.go's AssetServer.Handler is wired to (the
// fallback for any GET the embedded assets answer with os.ErrNotExist). It
// must delegate to the id-map lookup handler: known ids serve their file,
// everything else 404s rather than touching the filesystem by path.
func TestMediaHandlerDelegatesToPackLookup(t *testing.T) {
	a, _ := loadedApp(t)
	srv := httptest.NewServer(a.mediaHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + mediaPackPrefix + "idle-a")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200 for a known id through mediaHandler, got %d", resp.StatusCode)
	}

	resp2, err := http.Get(srv.URL + mediaPackPrefix + "no-such-id")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404 for an unregistered id through mediaHandler, got %d", resp2.StatusCode)
	}
}

func TestBuildLaunchSpecNative(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatalf("load: %v", err)
	}
	models := a.Config()
	if len(models) == 0 {
		t.Fatal("expected at least one model in picker")
	}
	// B2b: the picker includes both native and routed models, each flagged.
	var sawNative, sawRouted bool
	for _, m := range models {
		if m.Routed {
			sawRouted = true
		} else {
			sawNative = true
			if !m.Ready {
				t.Errorf("native model %s should always be Ready", m.ID)
			}
		}
	}
	if !sawNative {
		t.Error("expected at least one native model in picker")
	}
	if !sawRouted {
		t.Error("expected at least one routed model in picker (B2b)")
	}
}

func TestRegistryAndStats(t *testing.T) {
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	// Seed a session record directly (avoid spawning tmux/claude here).
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "proj", Cwd: "/tmp/x", Model: "claude-opus-4-8", Provider: "anthropic",
			LaunchedAt: a.now(), Status: "active"},
	}
	st := a.SessionStats("@1")
	if st.Model != "claude-opus-4-8" || st.Provider != "anthropic" || st.Status != "active" {
		t.Errorf("stats basics wrong: %+v", st)
	}
	if st.UptimeSeconds < 0 {
		t.Errorf("uptime negative")
	}
	// Unknown window → zero-value, no panic.
	_ = a.SessionStats("@nope")
}

// fakeNotifier/fakeEmitter are shared test doubles. They carry their own
// mutex because TestSessionStatsHandleNotifyNoRace drives handleNotify (and
// therefore these methods) from many goroutines concurrently; without
// synchronization here, -race flags a race in the double itself rather than
// in the production code under test.
type fakeNotifier struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeNotifier) Notify(title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return nil
}

type fakeEmitter struct {
	mu     sync.Mutex
	events []string
}

func (f *fakeEmitter) Emit(event string, data ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

func TestNotifyBackgroundVsFocused(t *testing.T) {
	a := NewApp()
	fn := &fakeNotifier{}
	fe := &fakeEmitter{}
	a.notifier = fn
	a.emitter = fe
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "bg", Cwd: "/tmp/a", Status: "active"},
		"@2": {Name: "fg", Cwd: "/tmp/b", Status: "active"},
	}
	a.current = "@2" // @2 is focused

	// Finish on the BACKGROUND session (@1, cwd /tmp/a) -> notify + event.
	a.handleNotify([]byte(`{"session_id":"s1","cwd":"/tmp/a","transcript_path":"/tmp/a/s1.jsonl","hook_event_name":"Stop"}`))
	if fn.calls != 1 {
		t.Errorf("expected 1 desktop notify for background, got %d", fn.calls)
	}
	// handleNotify emits session:finished and, via pushCompanion, companion:state.
	// Asserted as an exact set rather than "session:finished is present": the
	// point of this assertion is that a background finish emits nothing
	// unexpected, and a presence check would not notice a third event.
	if want := []string{"session:finished", "companion:state"}; !slices.Equal(fe.events, want) {
		t.Errorf("events = %v, want %v", fe.events, want)
	}
	if a.sessions["@1"].Status != "finished" {
		t.Errorf("bg session status = %q", a.sessions["@1"].Status)
	}
	if a.sessions["@1"].TranscriptPath == "" {
		t.Error("transcript path not recorded from payload")
	}

	// Finish on the FOCUSED session (@2, cwd /tmp/b) -> NO desktop notify.
	a.handleNotify([]byte(`{"session_id":"s2","cwd":"/tmp/b","transcript_path":"/tmp/b/s2.jsonl","hook_event_name":"Stop"}`))
	if fn.calls != 1 {
		t.Errorf("focused session must not desktop-notify; calls=%d", fn.calls)
	}
}

func TestSessionStatsHandleNotifyNoRace(t *testing.T) {
	a := NewApp()
	a.notifier = &fakeNotifier{}
	a.emitter = &fakeEmitter{}
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "x", Cwd: "/tmp/z", Model: "claude-opus-4-8", Provider: "anthropic", LaunchedAt: a.now(), Status: "active"},
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); _ = a.SessionStats("@1") }()
		go func() {
			defer wg.Done()
			a.handleNotify([]byte(`{"session_id":"s","cwd":"/tmp/z","transcript_path":"/tmp/z/s.jsonl"}`))
		}()
	}
	wg.Wait()
}

func TestTranscriptStatsCache(t *testing.T) {
	a := NewApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	line := `{"type":"assistant","message":{"usage":{"input_tokens":100,"cache_read_input_tokens":50,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(path, []byte(line+line), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, turns := a.transcriptStats(path)
	if ctx != 150 || turns != 2 {
		t.Fatalf("ctx=%d turns=%d, want 150/2", ctx, turns)
	}
	// Second call at the same mtime must hit the cache and agree.
	if c2, t2 := a.transcriptStats(path); c2 != 150 || t2 != 2 {
		t.Errorf("cached read disagreed: ctx=%d turns=%d", c2, t2)
	}
	if _, ok := a.statCache[path]; !ok {
		t.Error("stat cache not populated")
	}
	// A missing file yields zeros, not a panic.
	if c, tn := a.transcriptStats(filepath.Join(dir, "nope.jsonl")); c != 0 || tn != 0 {
		t.Errorf("missing file should be 0/0, got %d/%d", c, tn)
	}
}

func TestHashConfig(t *testing.T) {
	base := hashConfig([]byte("yaml-a"), []string{"K=1", "J=2"})
	// Env order must not matter (routerConfigAndEnv builds it in catalog order).
	if base != hashConfig([]byte("yaml-a"), []string{"J=2", "K=1"}) {
		t.Error("hash must be order-independent over env")
	}
	// A changed model list (yaml) must change the hash → triggers a restart.
	if base == hashConfig([]byte("yaml-b"), []string{"K=1", "J=2"}) {
		t.Error("different yaml must produce a different hash")
	}
	// A newly-resolved key (new env entry) must change the hash.
	if base == hashConfig([]byte("yaml-a"), []string{"K=1", "J=2", "L=3"}) {
		t.Error("added key must produce a different hash")
	}
}

// TestEnsureRouterDetectsDrift proves the resolved config the restart decision
// keys on actually changes when a routed model's key becomes available — the
// Bedrock-404-after-first-start case. It compares hashes rather than launching
// litellm (that path is exercised by the router package's health test).
func TestEnsureRouterDetectsDrift(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.masterKey = "k"
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	y1, e1, _, _ := a.routerConfigAndEnv()
	before := hashConfig(y1, e1)
	// Add the AWS creds that were missing at first start.
	_ = secrets.Set(config.AWSAccessKeyEnv, "AKIA")
	_ = secrets.Set(config.AWSSecretKeyEnv, "secret")
	y2, e2, _, _ := a.routerConfigAndEnv()
	after := hashConfig(y2, e2)
	if before == after {
		t.Error("resolving new keys must change the config hash so ensureRouter restarts")
	}
	if !strings.Contains(string(y2), "bedrock/") {
		t.Error("bedrock models should now be in the yaml")
	}
}

func TestRouterConfigAndEnv(t *testing.T) {
	keyring.MockInit()
	_ = secrets.Set("ZEN_KEY", "sk-zen-xyz")
	// example.config.toml also carries bedrock models; provide the shared AWS
	// creds so nothing is reported missing.
	_ = secrets.Set(config.AWSAccessKeyEnv, "AKIA-test")
	_ = secrets.Set(config.AWSSecretKeyEnv, "aws-secret-test")

	a := NewApp()
	a.masterKey = "sk-master"
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	yaml, env, missing, err := a.routerConfigAndEnv()
	if err != nil {
		t.Fatalf("routerConfigAndEnv: %v", err)
	}
	if len(missing) != 0 {
		t.Errorf("expected no missing keys, got %v", missing)
	}
	if !strings.Contains(string(yaml), "os.environ/ZEN_KEY") || !strings.Contains(string(yaml), "sk-master") {
		t.Errorf("yaml missing key ref or master key: %s", yaml)
	}
	// Bedrock models resolve to bedrock/ upstreams with AWS cred refs (no api_key).
	if !strings.Contains(string(yaml), "bedrock/") ||
		!strings.Contains(string(yaml), "os.environ/"+config.AWSAccessKeyEnv) {
		t.Errorf("yaml missing bedrock model or AWS cred ref: %s", yaml)
	}
	joined := strings.Join(env, " ")
	if !strings.Contains(joined, "ZEN_KEY=sk-zen-xyz") ||
		!strings.Contains(joined, config.AWSAccessKeyEnv+"=AKIA-test") {
		t.Errorf("env missing resolved key(s): %v", env)
	}
}

func TestRouterConfigAndEnvReportsMissing(t *testing.T) {
	keyring.MockInit() // empty keychain
	a := NewApp()
	a.masterKey = "k"
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	_, _, missing, err := a.routerConfigAndEnv()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range missing {
		if m == "ZEN_KEY" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected ZEN_KEY in missing, got %v", missing)
	}
}

func TestKeyBindingsAndReady(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	// Initially the Zen key is unset → its model is not ready.
	models := a.Config()
	var zen *ModelInfo
	for i := range models {
		if models[i].ID == "kimi-k2.7-code" {
			zen = &models[i]
		}
	}
	if zen == nil {
		t.Fatal("routed model kimi-k2.7-code not in picker (routed models must be shown)")
	}
	if zen.Ready {
		t.Error("kimi-k2.7-code should not be ready with no key")
	}
	// KeyStatus lists ZEN_KEY as unset.
	if st := a.KeyStatus(); len(st) == 0 || st[0].Set {
		t.Errorf("expected an unset key in KeyStatus, got %v", st)
	}
	// Set it → ready flips.
	if err := a.SetKey("ZEN_KEY", "sk-zen"); err != nil {
		t.Fatal(err)
	}
	for _, m := range a.Config() {
		if m.ID == "kimi-k2.7-code" && !m.Ready {
			t.Error("kimi-k2.7-code should be ready after SetKey")
		}
	}
	// Clear → unset again.
	if err := a.ClearKey("ZEN_KEY"); err != nil {
		t.Fatal(err)
	}
	if v, _ := secrets.Get("ZEN_KEY"); v != "" {
		t.Error("key not cleared")
	}
}

func TestLaunchRoutedMissingKeyErrorsEarly(t *testing.T) {
	keyring.MockInit() // no keys
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	// kimi-k2.7-code is routed and has no key → must error WITHOUT starting the router
	// or launching tmux.
	_, err := a.LaunchSession(t.TempDir(), "kimi-k2.7-code", false, "", false, false)
	if err == nil {
		t.Fatal("expected error launching routed model with no key")
	}
	if a.router != nil && a.router.Running() {
		t.Error("router must not start when required key is missing")
	}
	if !strings.Contains(err.Error(), "ZEN_KEY") {
		t.Errorf("error should name the missing key_env, got %v", err)
	}
}

func TestRouterConfigAndEnvSkipsUnconfiguredProviders(t *testing.T) {
	keyring.MockInit()
	_ = secrets.Set("ZEN_KEY", "sk-zen")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "c.toml")
	os.WriteFile(cfgPath, []byte(`
default_model = "m-ready"
[[models]]
id = "m-ready"
provider = "zen"
upstream = "openai/m-ready"
api_base = "https://x/v1"
key_env = "ZEN_KEY"
[[models]]
id = "m-missing"
provider = "zen"
upstream = "openai/m-missing"
api_base = "https://x/v1"
key_env = "OTHER_KEY"
`), 0o600)
	a := NewApp()
	a.masterKey = "k"
	if err := a.loadConfigFrom(cfgPath); err != nil {
		t.Fatal(err)
	}
	yaml, env, missing, err := a.routerConfigAndEnv()
	if err != nil {
		t.Fatal(err)
	}
	s := string(yaml)
	if !strings.Contains(s, "m-ready") {
		t.Error("ready model missing from yaml")
	}
	if strings.Contains(s, "m-missing") {
		t.Error("unconfigured model must be excluded from yaml")
	}
	if strings.Join(env, " ") != "ZEN_KEY=sk-zen" {
		t.Errorf("env=%v", env)
	}
	found := false
	for _, m := range missing {
		if m == "OTHER_KEY" {
			found = true
		}
	}
	if !found {
		t.Errorf("OTHER_KEY should be reported missing, got %v", missing)
	}
}

// A ready ollama-cloud model must carry OLLAMA_API_BASE into the proxy env, or
// LiteLLM's startup model-info lookup hits localhost:11434 once per model and
// blows the health deadline (see router.ModelInfoEnv).
func TestRouterConfigAndEnvSetsOllamaAPIBase(t *testing.T) {
	keyring.MockInit()
	t.Setenv("OLLAMA_API_BASE", "")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "c.toml")
	os.WriteFile(cfgPath, []byte(`
default_model = "ollama-kimi-k3"
[[models]]
id = "ollama-kimi-k3"
provider = "ollama-cloud"
upstream = "ollama_chat/kimi-k3"
[[providers]]
type = "ollama-cloud"
api_base = "https://ollama.com"
`), 0o600)
	a := NewApp()
	a.masterKey = "k"
	if err := a.loadConfigFrom(cfgPath); err != nil {
		t.Fatal(err)
	}
	// No key yet: the model is not ready, so nothing ollama belongs in the env.
	_, env, _, err := a.routerConfigAndEnv()
	if err != nil {
		t.Fatal(err)
	}
	if j := strings.Join(env, " "); strings.Contains(j, "OLLAMA_API_BASE") {
		t.Errorf("OLLAMA_API_BASE set for a model that is not ready: %v", env)
	}

	_ = secrets.Set(config.OllamaKeyEnv, "sk-ollama")
	_, env, _, err = a.routerConfigAndEnv()
	if err != nil {
		t.Fatal(err)
	}
	if j := strings.Join(env, " "); !strings.Contains(j, "OLLAMA_API_BASE=https://ollama.com") {
		t.Errorf("env missing OLLAMA_API_BASE for a ready ollama model: %v", env)
	}
}

func TestCatalogAddRemove(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "c.toml")
	os.WriteFile(cfgPath, []byte(`
default_model = "claude-opus-4-8"
[[models]]
id = "claude-opus-4-8"
label = "Opus"
provider = "anthropic"
`), 0o600)

	a := NewApp()
	if err := a.loadConfigFrom(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := a.AddProvider(config.ProviderOpencodeGo, "", ""); err != nil {
		t.Fatalf("AddProvider: %v", err)
	}
	// Add a routed model.
	if err := a.AddModel(ModelInput{ID: "kimi", Label: "Kimi", Provider: config.ProviderOpencodeGo,
		Upstream: "openai/kimi"}); err != nil {
		t.Fatalf("AddModel: %v", err)
	}
	// It's in the in-memory catalog AND persisted.
	if _, ok := a.cfg.Model("kimi"); !ok {
		t.Error("model not added in-memory")
	}
	reloaded, _ := configLoad(cfgPath)
	if _, ok := reloaded.Model("kimi"); !ok {
		t.Error("model not persisted to disk")
	}
	// Validation: dup id, and routed without upstream.
	if err := a.AddModel(ModelInput{ID: "kimi", Provider: config.ProviderOpencodeGo, Upstream: "x"}); err == nil {
		t.Error("expected dup-id rejection")
	}
	if err := a.AddModel(ModelInput{ID: "bad", Provider: config.ProviderOpencodeGo}); err == nil {
		t.Error("expected routed-without-upstream rejection")
	}
	// Remove.
	if err := a.RemoveModel("kimi"); err != nil {
		t.Fatalf("RemoveModel: %v", err)
	}
	if _, ok := a.cfg.Model("kimi"); ok {
		t.Error("model not removed")
	}
	// Cannot remove the default model.
	if err := a.RemoveModel("claude-opus-4-8"); err == nil {
		t.Error("expected refusal to remove default_model")
	}
}

func configLoad(p string) (config.Config, error) { return config.Load(p) }

func TestCatalogConcurrentReadWriteNoRace(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "c.toml")
	os.WriteFile(cfgPath, []byte("default_model = \"a\"\n[[models]]\nid = \"a\"\nprovider = \"anthropic\"\n"), 0o600)
	a := NewApp()
	if err := a.loadConfigFrom(cfgPath); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); _ = a.Config() }()
		go func() { defer wg.Done(); _ = a.KeyStatus() }()
		go func(n int) {
			defer wg.Done()
			_ = a.AddModel(ModelInput{ID: fmt.Sprintf("m%d", n), Provider: "anthropic"})
		}(i)
	}
	wg.Wait()
}

// captureHost is a fake tmux.Host for tests: it records Launch/Kill/SendKeys
// calls instead of shelling out to real tmux.
type captureHost struct {
	mu       sync.Mutex
	launched []tmux.LaunchSpec
	killed   []string
	windows  []tmux.WindowState
	sentKeys []string // windowID+"\x00"+text, one per SendKeys call
	// launchErr, when set, makes every Launch call fail instead of
	// succeeding — the seam that lets tests exercise startSession's error
	// path from above (LaunchSession, SwapModel) without a real tmux.
	launchErr error
	pasted    []string // windowID+"\x00"+text, one per Paste call
	// pasteErr, when set, makes every Paste fail.
	pasteErr error
}

func (c *captureHost) Launch(s tmux.LaunchSpec) (tmux.WindowState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.launchErr != nil {
		return tmux.WindowState{}, c.launchErr
	}
	c.launched = append(c.launched, s)
	return tmux.WindowState{ID: "@sw", Name: s.WindowName}, nil
}
func (c *captureHost) List(string) ([]tmux.WindowState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.windows, nil
}
func (c *captureHost) Kill(_, id string) error {
	c.mu.Lock()
	c.killed = append(c.killed, id)
	c.mu.Unlock()
	return nil
}
func (c *captureHost) Rename(string, string, string) error { return nil }
func (c *captureHost) SendKeys(windowID, text string) error {
	c.mu.Lock()
	c.sentKeys = append(c.sentKeys, windowID+"\x00"+text)
	c.mu.Unlock()
	return nil
}

func (c *captureHost) Paste(windowID, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pasteErr != nil {
		return c.pasteErr
	}
	c.pasted = append(c.pasted, windowID+"\x00"+text)
	return nil
}

func TestStartSessionNative(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	m, _ := a.cfg.Model("claude-opus-4-8")
	info, err := a.startSession("/tmp/p", m, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.launched) != 1 {
		t.Fatalf("expected 1 launch, got %d", len(ch.launched))
	}
	spec := ch.launched[0]
	if len(spec.Command) != 3 || spec.Command[0] != "claude" || spec.Command[1] != "--session-id" ||
		!uuidRe.MatchString(spec.Command[2]) {
		t.Fatalf("command = %v, want claude --session-id <uuid>", spec.Command)
	}
	if a.sessions[info.WindowID].ClaudeSessionID != spec.Command[2] {
		t.Fatal("session id not recorded at launch")
	}
	if spec.Env["ANTHROPIC_MODEL"] != "claude-opus-4-8" {
		t.Errorf("env=%v", spec.Env)
	}
	// The model is recorded against the window id rather than stamped as a tmux
	// option: psmux applies window options to every window, so the marker read
	// back whatever was written last (see internal/winstate).
	if rec, ok := a.windows.Get(info.WindowID); !ok || rec.Model != "claude-opus-4-8" {
		t.Errorf("window state = %+v (found=%v), want model claude-opus-4-8", rec, ok)
	}
	if _, ok := a.sessions[info.WindowID]; !ok {
		t.Error("not recorded")
	}
}

func TestSwapRoutedMissingKeyDoesNotKill(t *testing.T) {
	keyring.MockInit() // no keys
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	a.sessions = map[string]*sessionRec{"@1": {Name: "s", Cwd: "/tmp/z", Model: "claude-opus-4-8", Provider: "anthropic", Status: "active"}}
	a.current = "@1"
	// swap to a routed model with no key -> error, and the old window must NOT be killed.
	if _, err := a.SwapModel("@1", "glm-5.2", false); err == nil {
		t.Fatal("expected error swapping to routed model with no key")
	}
	if len(ch.killed) != 0 {
		t.Errorf("old window killed on failed swap: %v", ch.killed)
	}
	if _, ok := a.sessions["@1"]; !ok {
		t.Error("session removed on failed swap")
	}
}

func TestSwapNativeResumesById(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	a.sessions = map[string]*sessionRec{"@1": {Name: "myproj", Cwd: "/tmp/z", Model: "claude-opus-4-8", Provider: "anthropic", ClaudeSessionID: "sid-123", Status: "active"}}
	a.current = "@1"
	// The conversation exists on disk, so the swap resumes it.
	a.ledger.projectsRoot = t.TempDir()
	tp := a.ledger.transcriptPath("/tmp/z", "sid-123")
	os.MkdirAll(filepath.Dir(tp), 0o755)
	os.WriteFile(tp, []byte("{}\n"), 0o600)
	info, err := a.SwapModel("@1", "claude-sonnet-5", false)
	if err != nil {
		t.Fatalf("SwapModel: %v", err)
	}
	if len(ch.killed) != 1 || ch.killed[0] != "@1" {
		t.Errorf("old window not killed: %v", ch.killed)
	}
	if len(ch.launched) != 1 {
		t.Fatalf("expected 1 relaunch, got %d", len(ch.launched))
	}
	cmd := ch.launched[0].Command
	if len(cmd) != 3 || cmd[0] != "claude" || cmd[1] != "--resume" || cmd[2] != "sid-123" {
		t.Errorf("resume command wrong: %v", cmd)
	}
	if ch.launched[0].Env["ANTHROPIC_MODEL"] != "claude-sonnet-5" {
		t.Errorf("new model env wrong: %v", ch.launched[0].Env)
	}
	if info.Name != "myproj" {
		t.Errorf("name not preserved: %q", info.Name)
	}
}

func TestSwapHandleNotifyNoRace(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	a.host = &captureHost{}
	a.notifier = &fakeNotifier{}
	a.emitter = &fakeEmitter{}
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "s", Cwd: "/tmp/z", Model: "claude-opus-4-8", Provider: "anthropic", Status: "active"},
	}
	a.current = "@1"
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			a.handleNotify([]byte(`{"session_id":"s","cwd":"/tmp/z","transcript_path":"/tmp/z/s.jsonl"}`))
		}()
		go func() {
			defer wg.Done()
			_, _ = a.SwapModel("@1", "claude-sonnet-5", false)
		}()
	}
	wg.Wait()
}

func TestReconcileAdoptsOrphanWindows(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	// A window surviving from a prior run: in tmux, not in the registry.
	// Its name equals a catalog model label so the model is recovered.
	label := ""
	for _, m := range a.cfg.Models {
		if m.ID == "claude-opus-4-8" {
			label = m.Label
		}
	}
	a.host = &captureHost{windows: []tmux.WindowState{{ID: "@0", Name: label, Cwd: "/tmp/proj"}}}

	// Before reconcile the registry is empty -> SwapModel would say "unknown session".
	a.reconcile(a.reconcileWindows())

	a.mu.Lock()
	r := a.sessions["@0"]
	a.mu.Unlock()
	if r == nil {
		t.Fatal("orphan window @0 not adopted")
	}
	if r.Cwd != "/tmp/proj" {
		t.Errorf("cwd not recovered: %q", r.Cwd)
	}
	if r.Model != "claude-opus-4-8" {
		t.Errorf("model not recovered from window name: %q", r.Model)
	}
}

func TestEnableRemoteControlNativeSendsSlashCommand(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	s, err := a.LaunchSession(t.TempDir(), "claude-opus-4-8", false, "", false, false)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if err := a.EnableRemoteControl(s.WindowID); err != nil {
		t.Fatalf("EnableRemoteControl: %v", err)
	}
	want := s.WindowID + "\x00" + "/remote-control " + s.Name
	if len(ch.sentKeys) == 0 || ch.sentKeys[len(ch.sentKeys)-1] != want {
		t.Fatalf("send-keys not recorded, got %v (want %q)", ch.sentKeys, want)
	}
	st := a.SessionStats(s.WindowID)
	if !st.RemoteControl {
		t.Fatal("stats should report remoteControl=true")
	}
}

// TestEnableRemoteControlRejectsRouted seeds a routed session record directly
// (rather than going through LaunchSession, which would need a live litellm
// router + a real key — see TestSwapRoutedMissingKeyDoesNotKill for the same
// pattern) to exercise EnableRemoteControl's provider check in isolation.
func TestEnableRemoteControlRejectsRouted(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	a.host = &captureHost{}
	a.sessions = map[string]*sessionRec{
		"@1": {Name: "go-session", Cwd: "/tmp/z", Model: "kimi-k2.7-code", Provider: "opencode-go",
			LaunchedAt: a.now(), Status: "active"},
	}
	if err := a.EnableRemoteControl("@1"); err == nil {
		t.Fatal("expected error for routed session")
	}
}

func TestLaunchSessionRemoteControlFlagAppendsArg(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	if _, err := a.LaunchSession(t.TempDir(), "claude-opus-4-8", true, "", false, false); err != nil {
		t.Fatalf("launch: %v", err)
	}
	if len(ch.launched) != 1 {
		t.Fatalf("expected 1 launch, got %d", len(ch.launched))
	}
	cmd := ch.launched[0].Command
	joined := strings.Join(cmd, " ")
	if !strings.Contains(joined, "--remote-control") {
		t.Fatalf("claude args missing --remote-control: %v", cmd)
	}
}

func TestLaunchSessionRemoteControlRejectsRouted(t *testing.T) {
	keyring.MockInit() // no keys — must fail on the routed+RC check, not the missing-key check
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	a.host = &captureHost{}
	if _, err := a.LaunchSession(t.TempDir(), "kimi-k2.7-code", true, "", false, false); err == nil {
		t.Fatal("expected pre-launch error for routed + RC")
	}
}

// A native→native swap must re-enable Remote Control on the relaunched
// session (the old process — and its RC bridge — dies with the window).
func TestSwapCarriesRemoteControlToNativeTarget(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	s, err := a.LaunchSession(t.TempDir(), "claude-opus-4-8", true, "", false, false)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	info, err := a.SwapModel(s.WindowID, "claude-sonnet-5", false)
	if err != nil {
		t.Fatalf("swap: %v", err)
	}
	last := ch.launched[len(ch.launched)-1]
	joined := strings.Join(last.Command, " ")
	if !strings.Contains(joined, "--remote-control") {
		t.Fatalf("swap relaunch args missing --remote-control: %v", last.Command)
	}
	if st := a.SessionStats(info.WindowID); !st.RemoteControl {
		t.Fatal("swapped session should keep remoteControl=true")
	}
}

// newProviderTestApp builds an App with a fresh keyring and config.Default(),
// backed by a scratch configPath, for provider-resolution tests.
func newProviderTestApp(t *testing.T) *App {
	t.Helper()
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Default()
	return a
}

func TestSnapshotModelsResolvesProviderFields(t *testing.T) {
	a := newProviderTestApp(t)
	a.cfg = config.Config{
		Providers: []config.Provider{{Type: config.ProviderOpencodeGo, APIBase: config.ZenDefaultAPIBase}},
		Models: []config.Model{
			{ID: "glm", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2"},
		},
	}
	m := a.snapshotModels()[0]
	if m.APIBase != config.ZenDefaultAPIBase || m.KeyEnv != config.ZenKeyEnv {
		t.Fatalf("snapshotModels must resolve: %+v", m)
	}
	got, ok := a.modelByID("glm")
	if !ok || got.KeyEnv != config.ZenKeyEnv {
		t.Fatalf("modelByID must resolve: %+v %v", got, ok)
	}
}

func TestKeyStatusDerivesFromProviders(t *testing.T) {
	a := newProviderTestApp(t)
	a.cfg = config.Config{Models: []config.Model{{ID: "a", Provider: config.ProviderAnthropic}}}
	if got := a.KeyStatus(); len(got) != 0 {
		t.Fatalf("no defined providers -> no slots, got %+v", got)
	}
	a.cfg.Providers = []config.Provider{{Type: config.ProviderOpencodeGo, APIBase: config.ZenDefaultAPIBase}}
	got := a.KeyStatus()
	if len(got) != 1 || got[0].Env != config.ZenKeyEnv || got[0].Optional {
		t.Fatalf("zen defined -> ZEN_KEY required slot, got %+v", got)
	}
	a.cfg.Providers = append(a.cfg.Providers, config.Provider{Type: config.ProviderBedrock, Region: "us-east-1"})
	envs := map[string]bool{}
	for _, k := range a.KeyStatus() {
		envs[k.Env] = k.Optional
	}
	if len(envs) != 4 {
		t.Fatalf("want ZEN + AWS trio, got %+v", envs)
	}
	if envs[config.AWSAccessKeyEnv] || envs[config.AWSSecretKeyEnv] || !envs[config.AWSSessionTokenEnv] {
		t.Fatalf("AWS key+secret required, session token optional: %+v", envs)
	}
}

func TestAddRemoveProvider(t *testing.T) {
	a := newProviderTestApp(t)
	if err := a.AddProvider("nonsense", "", ""); err == nil {
		t.Fatal("unknown type must fail")
	}
	if err := a.AddProvider(config.ProviderOpencodeGo, "", ""); err != nil {
		t.Fatal(err)
	}
	if p, ok := a.cfg.ProviderByType(config.ProviderOpencodeGo); !ok || p.APIBase != config.ZenDefaultAPIBase {
		t.Fatalf("empty api_base must default: %+v", p)
	}
	if err := a.AddProvider(config.ProviderOpencodeGo, "", ""); err == nil {
		t.Fatal("duplicate must fail")
	}
	// RemoveProvider drops the entry and its models.
	a.cfg.Models = append(a.cfg.Models, config.Model{ID: "glm", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2"})
	if err := a.RemoveProvider(config.ProviderOpencodeGo); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.cfg.ProviderByType(config.ProviderOpencodeGo); ok {
		t.Fatal("provider entry must be gone")
	}
	if _, ok := a.cfg.Model("glm"); ok {
		t.Fatal("provider's models must be gone")
	}
	// Refuse removal that would delete the default model.
	a.cfg.DefaultModel = "glm2"
	a.cfg.Providers = []config.Provider{{Type: config.ProviderOpencodeGo, APIBase: config.ZenDefaultAPIBase}}
	a.cfg.Models = append(a.cfg.Models, config.Model{ID: "glm2", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2"})
	if err := a.RemoveProvider(config.ProviderOpencodeGo); err == nil {
		t.Fatal("must refuse removing provider of default model")
	}
}

// A missing config file is first-run: Commander must seed the starter catalog
// and boot launchable (the public README promises zero-config first launch).
func TestLoadConfigMissingFileSeedsDefaults(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	if err := a.loadConfigFrom(path); err != nil {
		t.Fatalf("first-run load: %v", err)
	}
	if len(a.cfg.Models) == 0 {
		t.Fatal("seeded config has no models")
	}
	if a.configPath != path {
		t.Fatalf("configPath not set: %q", a.configPath)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not written: %v", err)
	}
	// AddModel must persist against the seeded path (the old bug: empty
	// configPath made Save rename into "").
	if err := a.AddModel(ModelInput{ID: "x-test", Provider: "anthropic", Label: "X"}); err != nil {
		t.Fatalf("AddModel after seed: %v", err)
	}
}

func TestAddModelRequiresDefinedProviderAndPersistsClean(t *testing.T) {
	a := newProviderTestApp(t)
	err := a.AddModel(ModelInput{ID: "glm", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2"})
	if err == nil || !strings.Contains(err.Error(), "define") {
		t.Fatalf("undefined provider must be rejected with guidance, got %v", err)
	}
	if err := a.AddProvider(config.ProviderOpencodeGo, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.AddModel(ModelInput{ID: "glm", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := a.cfg.Model("glm")
	if raw.KeyEnv != "" || raw.APIBase != "" {
		t.Fatalf("persisted model must not carry inline provider fields: %+v", raw)
	}
	resolved, _ := a.modelByID("glm")
	if resolved.KeyEnv != config.ZenKeyEnv || resolved.APIBase != config.ZenDefaultAPIBase {
		t.Fatalf("resolution must supply fields: %+v", resolved)
	}
}

func TestGetBuildInfoReflectsVars(t *testing.T) {
	a := NewApp()
	got := a.GetBuildInfo()
	if got.Version != appVersion || got.Commit != appCommit || got.BuildDate != appBuildDate {
		t.Fatalf("GetBuildInfo mismatch: %+v vs %q/%q/%q", got, appVersion, appCommit, appBuildDate)
	}
	if got.Version == "" {
		t.Error("version must default to non-empty (\"dev\") when not built with ldflags")
	}
}

// A native launch sets only ANTHROPIC_MODEL, so it is the ClearEnv list — not
// the Env map — that keeps a routed session's proxy variables from being
// inherited. Without it every native session went to the LiteLLM proxy and
// answered as whichever routed model was launched first.
func TestStartSessionClearsEveryManagedEnvVar(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	m, _ := a.cfg.Model("claude-opus-4-8")
	if _, err := a.startSession("/tmp/p", m, nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(ch.launched) != 1 {
		t.Fatalf("expected 1 launch, got %d", len(ch.launched))
	}
	cleared := map[string]bool{}
	for _, k := range ch.launched[0].ClearEnv {
		cleared[k] = true
	}
	// Spelled out rather than ranged over launch.EnvKeys(): ClearEnv is set from
	// that same function, so comparing the two would assert a list against
	// itself and pass for any contents, including an empty one.
	for _, k := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
		if !cleared[k] {
			t.Errorf("%s not in ClearEnv; a routed launch could leave it behind", k)
		}
	}
}

// mergeAnthropic is the launch-time catalog refresh. It must add what is
// missing, leave the user's edits alone, and stamp the revision so it does not
// run again until the catalog itself changes.
func TestMergeAnthropicIsAddOnly(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	dir := t.TempDir()
	a.configPath = filepath.Join(dir, "config.toml")
	// A config from an older build: one model, renamed and repriced by hand,
	// and no catalog revision.
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []config.Model{
			{ID: "claude-opus-4-8", Label: "MY OPUS", Provider: config.ProviderAnthropic, MaxInputTokens: 123_456},
		},
	}

	if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
		t.Fatalf("mergeAnthropic: %v", err)
	}
	if a.cfg.AnthropicCatalogRev != anthropic.CatalogRev {
		t.Errorf("revision not stamped: %d", a.cfg.AnthropicCatalogRev)
	}
	// The hand-edited entry survives untouched.
	m, ok := a.cfg.Model("claude-opus-4-8")
	if !ok || m.Label != "MY OPUS" || m.MaxInputTokens != 123_456 {
		t.Errorf("user edits clobbered: %+v", m)
	}
	// Everything else in the catalog is now present, exactly once.
	counts := map[string]int{}
	for _, x := range a.cfg.Models {
		counts[x.ID]++
	}
	for _, want := range config.AnthropicModels() {
		if counts[want.ID] != 1 {
			t.Errorf("%s appears %d times, want 1", want.ID, counts[want.ID])
		}
	}
	if _, ok := a.cfg.Model(anthropic.DefaultID); !ok {
		t.Errorf("%s was not added", anthropic.DefaultID)
	}

	// Re-running changes nothing and rewrites nothing.
	before := len(a.cfg.Models)
	if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
		t.Fatalf("second mergeAnthropic: %v", err)
	}
	if len(a.cfg.Models) != before {
		t.Errorf("second merge changed the catalog: %d -> %d", before, len(a.cfg.Models))
	}

	// The merged config must survive a round trip through Load, which rejects a
	// default_model that is not in the catalog.
	if _, err := config.Load(a.configPath); err != nil {
		t.Errorf("merged config does not load: %v", err)
	}
}

// A deliberate deletion must not come back on every launch — only after the
// catalog revision moves. refreshAnthropicModels is the gate.
func TestRefreshSkipsMergeWhenRevisionIsCurrent(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	dir := t.TempDir()
	a.configPath = filepath.Join(dir, "config.toml")
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: anthropic.DefaultID,
		Models: []config.Model{
			{ID: anthropic.DefaultID, Label: "Anthropic · Opus 5", Provider: config.ProviderAnthropic, MaxInputTokens: 1_000_000, MaxOutputTokens: 128_000},
		},
		AnthropicCatalogRev: anthropic.CatalogRev,
	}
	a.refreshAnthropicModels()
	if len(a.cfg.Models) != 1 {
		t.Errorf("models the user removed were re-added: %+v", a.cfg.Models)
	}
}

// The picker preselects config's default_model, so Config has to say which one
// that is. Without it the frontend fell back to the first catalog entry, which
// after a catalog merge is not the newest model but the oldest.
func TestConfigMarksTheDefaultModel(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, m := range a.Config() {
		if m.Default {
			marked = append(marked, m.ID)
		}
	}
	if len(marked) != 1 || marked[0] != a.cfg.DefaultModel {
		t.Errorf("Config marked %v as default, want exactly [%s]", marked, a.cfg.DefaultModel)
	}
}

func TestAddProviderOllamaDefaultsAPIBase(t *testing.T) {
	a := newProviderTestApp(t)
	if err := a.AddProvider(config.ProviderOllama, "", ""); err != nil {
		t.Fatal(err)
	}
	p, ok := a.cfg.ProviderByType(config.ProviderOllama)
	if !ok {
		t.Fatal("provider not defined")
	}
	if p.APIBase != config.OllamaDefaultAPIBase {
		t.Errorf("APIBase = %q, want %q", p.APIBase, config.OllamaDefaultAPIBase)
	}
}

func TestListProvidersOllamaActiveAndPrefill(t *testing.T) {
	a := newProviderTestApp(t)
	// Undefined: the row still shows the endpoint it would use.
	var undef ProviderInfo
	for _, p := range a.ListProviders() {
		if p.Type == config.ProviderOllama {
			undef = p
		}
	}
	if undef.Type == "" {
		t.Fatal("ollama-cloud missing from ListProviders")
	}
	if undef.APIBase != config.OllamaDefaultAPIBase {
		t.Errorf("undefined APIBase = %q, want prefill %q", undef.APIBase, config.OllamaDefaultAPIBase)
	}
	if undef.Active {
		t.Error("undefined provider must not be active")
	}
}

func TestAddModelOllamaDerivesID(t *testing.T) {
	a := newProviderTestApp(t)
	if err := a.AddProvider(config.ProviderOllama, "", ""); err != nil {
		t.Fatal(err)
	}
	// The drawer's manual-add path mangles dots and colons; whatever it sends,
	// the backend derives the canonical ID from the upstream.
	err := a.AddModel(ModelInput{
		ID: "gpt-oss-120b", Label: "Ollama · gpt-oss:120b",
		Provider: config.ProviderOllama, Upstream: "gpt-oss:120b",
	})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := a.cfg.Model("ollama-gpt-oss:120b")
	if !ok {
		t.Fatalf("model not stored under the derived id; catalog = %+v", a.cfg.Models)
	}
	if m.Upstream != "ollama_chat/gpt-oss:120b" {
		t.Errorf("upstream = %q, want ollama_chat/gpt-oss:120b", m.Upstream)
	}
	if m.APIBase != "" || m.KeyEnv != "" || m.Region != "" {
		t.Errorf("provider-supplied fields must be cleared, got %+v", m)
	}
}

func TestAddModelOllamaRequiresProvider(t *testing.T) {
	a := newProviderTestApp(t)
	err := a.AddModel(ModelInput{ID: "x", Provider: config.ProviderOllama, Upstream: "glm-5.3"})
	if err == nil {
		t.Fatal("adding an ollama model with no provider defined must error")
	}
}

func TestDiscoverOllamaModelsRequiresProvider(t *testing.T) {
	a := newProviderTestApp(t)
	if _, err := a.DiscoverOllamaModels(); err == nil {
		t.Fatal("discovery with no provider defined must error")
	}
}

func TestSessionStatBandsOllamaByContext(t *testing.T) {
	a := newProviderTestApp(t)
	a.cfg.Models = append(a.cfg.Models, config.Model{
		ID: "ollama-glm-5.3", Provider: config.ProviderOllama,
		Upstream: "ollama_chat/glm-5.3",
	})
	m, ok := a.modelByID("ollama-glm-5.3")
	if !ok {
		t.Fatal("model not found")
	}
	// Routed and reporting no limits of its own, so the meter needs the
	// fallback window rather than a zero divisor.
	if got := m.ContextWindow(); got != config.DefaultContextWindow {
		t.Errorf("ollama ContextWindow = %d, want the %d fallback", got, config.DefaultContextWindow)
	}
}

// --- Anthropic model discovery -------------------------------------------

// An exported API key wins over the Claude Code login, matching the SDKs' own
// precedence: someone who went to the trouble of exporting one meant it.
func TestAnthropicCredentialPrefersAPIKey(t *testing.T) {
	keyring.MockInit()
	t.Setenv(anthropic.KeyEnv, "sk-explicit")
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) { return "oat-from-keychain", nil }
	defer func() { oauthTokenFn = oldFn }()

	got := NewApp().anthropicCredential()
	if got.Token != "sk-explicit" {
		t.Errorf("token = %q, want the exported key", got.Token)
	}
	if got.OAuth {
		t.Error("an API key must not be flagged OAuth; it goes in x-api-key")
	}
}

// The subscription login is the path that actually exists on most installs.
// Before this, discovery required a key and so never ran for them at all.
func TestAnthropicCredentialFallsBackToClaudeLogin(t *testing.T) {
	keyring.MockInit()
	t.Setenv(anthropic.KeyEnv, "")
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) { return "oat-from-keychain", nil }
	defer func() { oauthTokenFn = oldFn }()

	got := NewApp().anthropicCredential()
	if got.Token != "oat-from-keychain" || !got.OAuth {
		t.Errorf("want the keychain token flagged OAuth, got %+v", got)
	}
}

func TestAnthropicCredentialEmptyWhenNothingAvailable(t *testing.T) {
	keyring.MockInit()
	t.Setenv(anthropic.KeyEnv, "")
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) { return "", fmt.Errorf("no login") }
	defer func() { oauthTokenFn = oldFn }()

	if got := NewApp().anthropicCredential(); !got.Empty() {
		t.Errorf("want an empty credential, got %+v", got)
	}
}

// With no credential the pass must fail loudly rather than returning nil, or
// the drawer's refresh button reports success having done nothing.
func TestRefreshModelsReportsMissingCredential(t *testing.T) {
	keyring.MockInit()
	t.Setenv(anthropic.KeyEnv, "")
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) { return "", fmt.Errorf("no login") }
	defer func() { oauthTokenFn = oldFn }()

	err := NewApp().RefreshModels()
	if err == nil {
		t.Fatal("expected an error with no credential")
	}
	if !strings.Contains(err.Error(), "claude") {
		t.Errorf("the error should say how to fix it, got %v", err)
	}
}

// Launch, the daily ticker, and the refresh button can all fire at once. Two
// passes merging concurrently would race on a.cfg between read and persist, so
// the second must bow out instead of running.
func TestRunDiscoveryDoesNotOverlap(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.discovering.Store(true) // stand in for a pass already in flight
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) {
		t.Error("a second pass must not reach the credential while one is running")
		return "", fmt.Errorf("unreachable")
	}
	defer func() { oauthTokenFn = oldFn }()

	if err := a.runDiscovery(); err != nil {
		t.Errorf("a skipped pass is not a failure, got %v", err)
	}
}

// Discovery merges live results into the catalog add-only, keeping the token
// limits the API reported so the session meter has a real window to divide by.
func TestRunDiscoveryMergesNewModels(t *testing.T) {
	keyring.MockInit()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer oat-live" {
			t.Errorf("Authorization = %q, want the keychain token as a bearer", got)
		}
		w.Write([]byte(`{"data":[
			{"id":"claude-brand-new","display_name":"Brand New","max_input_tokens":2000000,"max_tokens":64000}
		]}`))
	}))
	defer srv.Close()
	oldBase := anthropic.APIBase
	anthropic.APIBase = srv.URL
	defer func() { anthropic.APIBase = oldBase }()

	t.Setenv(anthropic.KeyEnv, "")
	oldFn := oauthTokenFn
	oauthTokenFn = func() (string, error) { return "oat-live", nil }
	defer func() { oauthTokenFn = oldFn }()

	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Default()
	before := a.cfg.AnthropicCatalogRev

	if err := a.runDiscovery(); err != nil {
		t.Fatalf("runDiscovery: %v", err)
	}
	m, ok := a.cfg.Model("claude-brand-new")
	if !ok {
		t.Fatal("discovered model was not merged into the catalog")
	}
	if m.MaxInputTokens != 2_000_000 || m.MaxOutputTokens != 64_000 {
		t.Errorf("reported limits were dropped: %+v", m)
	}
	if m.Provider != config.ProviderAnthropic {
		t.Errorf("provider = %q, want %q", m.Provider, config.ProviderAnthropic)
	}
	// Discovery is not the built-in catalog; stamping the revision here would
	// suppress the next build's merge.
	if a.cfg.AnthropicCatalogRev != before {
		t.Errorf("discovery moved the catalog revision %d -> %d", before, a.cfg.AnthropicCatalogRev)
	}
}

// TestLiveAnthropicDiscovery drives the real thing: the actual Claude Code
// login out of the keychain, against the real Models API, through the real
// merge. Skipped unless COMMANDER_LIVE_ANTHROPIC=1, because it needs the
// network and a signed-in CLI.
//
// Worth keeping rather than running once by hand: every other test in this
// file stubs either the credential or the endpoint, so none of them would
// notice if the OAuth header shape stopped being accepted — which is exactly
// the failure that kept discovery silently dead before.
//
//	COMMANDER_LIVE_ANTHROPIC=1 go test ./ -run TestLiveAnthropicDiscovery -v
func TestLiveAnthropicDiscovery(t *testing.T) {
	if os.Getenv("COMMANDER_LIVE_ANTHROPIC") != "1" {
		t.Skip("set COMMANDER_LIVE_ANTHROPIC=1 to hit the real API")
	}
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Default()
	seeded := len(a.cfg.Models)

	if err := a.runDiscovery(); err != nil {
		t.Fatalf("live discovery failed: %v", err)
	}
	t.Logf("catalog went from %d to %d models", seeded, len(a.cfg.Models))
	for _, m := range a.cfg.Models {
		t.Logf("  %-30s ctx=%-9d out=%d", m.ID, m.MaxInputTokens, m.MaxOutputTokens)
	}
	// The whole point is that models the build predates get picked up.
	if len(a.cfg.Models) < seeded {
		t.Errorf("discovery removed models: %d -> %d", seeded, len(a.cfg.Models))
	}
	for _, m := range a.cfg.Models {
		if m.Provider != config.ProviderAnthropic {
			t.Errorf("%s has provider %q", m.ID, m.Provider)
		}
	}
	// Written through, not just held in memory.
	reloaded, err := config.Load(a.configPath)
	if err != nil {
		t.Fatalf("discovery did not leave a loadable config: %v", err)
	}
	if len(reloaded.Models) != len(a.cfg.Models) {
		t.Errorf("persisted %d models, in memory %d", len(reloaded.Models), len(a.cfg.Models))
	}
}

// Token limits are new, so every config written by an earlier build has none.
// Add-only on its own would leave those entries banding against the fallback
// window forever — the exact meter bug the limits were added to fix. The merge
// must backfill them while still leaving the user's own edits alone.
func TestMergeAnthropicBackfillsMissingLimits(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	// A config from before the limits existed: renamed by hand, no window.
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []config.Model{
			{ID: "claude-opus-4-8", Label: "MY OPUS", Provider: config.ProviderAnthropic},
		},
	}

	if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
		t.Fatalf("mergeAnthropic: %v", err)
	}
	m, ok := a.cfg.Model("claude-opus-4-8")
	if !ok {
		t.Fatal("model vanished")
	}
	if m.MaxInputTokens == 0 {
		t.Error("a pre-limits entry was not backfilled; its meter would stay on the fallback window")
	}
	if m.Label != "MY OPUS" {
		t.Errorf("backfill clobbered the user's rename: %+v", m)
	}
}

// Backfill must not overwrite limits that are already set, or it would undo a
// deliberate edit every launch.
func TestMergeAnthropicLeavesExistingLimitsAlone(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []config.Model{
			{ID: "claude-opus-4-8", Provider: config.ProviderAnthropic, MaxInputTokens: 42_000, MaxOutputTokens: 7},
		},
		AnthropicCatalogRev: anthropic.CatalogRev,
	}

	if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
		t.Fatalf("mergeAnthropic: %v", err)
	}
	m, _ := a.cfg.Model("claude-opus-4-8")
	if m.MaxInputTokens != 42_000 || m.MaxOutputTokens != 7 {
		t.Errorf("a deliberate limit was overwritten: %+v", m)
	}
}

// Four of the five model-listing surfaces read Config() rather than Models(),
// so without Provider here none of them can group. ModelDetail already has it.
func TestConfigCarriesProvider(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatalf("load: %v", err)
	}
	got := a.Config()
	if len(got) == 0 {
		t.Fatal("no models in picker payload")
	}
	for _, m := range got {
		if m.Provider == "" {
			t.Errorf("%s has an empty provider; the picker cannot group it", m.ID)
		}
	}
	var sawNative bool
	for _, m := range got {
		if m.Provider == config.ProviderAnthropic {
			sawNative = true
		}
	}
	if !sawNative {
		t.Error("expected at least one anthropic model from the example config")
	}
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestResumeLaunchDoesNotAddSessionID(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	m, _ := a.cfg.Model("claude-opus-4-8")
	if _, err := a.startSession("/tmp/p", m, []string{"--resume", "abc"}, ""); err != nil {
		t.Fatal(err)
	}
	cmd := strings.Join(ch.launched[0].Command, " ")
	if strings.Contains(cmd, "--session-id") || a.sessions["@sw"].ClaudeSessionID != "abc" {
		t.Fatalf("resume command = %q, sid = %q", cmd, a.sessions["@sw"].ClaudeSessionID)
	}
}

func TestStopRoutesBySessionIDInSharedFolder(t *testing.T) {
	a := NewApp()
	a.notifier = &fakeNotifier{}
	a.emitter = &fakeEmitter{}
	a.sessions = map[string]*sessionRec{
		"@old": {Name: "old", Cwd: "/tmp/shared", Status: "active"},                           // pre-upgrade: no id
		"@new": {Name: "new", Cwd: "/tmp/shared", Status: "active", ClaudeSessionID: "s-new"}, // launched with --session-id
	}
	a.handleNotify([]byte(`{"session_id":"s-new","cwd":"/tmp/shared","hook_event_name":"Stop"}`))
	if a.sessions["@new"].Status != "finished" || a.sessions["@old"].Status != "active" {
		t.Fatalf("by id: new=%s old=%s", a.sessions["@new"].Status, a.sessions["@old"].Status)
	}
	a.handleNotify([]byte(`{"session_id":"s-old","cwd":"/tmp/shared","hook_event_name":"Stop"}`))
	if a.sessions["@old"].Status != "finished" {
		t.Fatal("pre-upgrade session must still finish via the cwd fallback")
	}
	a.handleNotify([]byte(`{"session_id":"s-new","cwd":"/tmp/shared","hook_event_name":"Notification","notification_type":"permission_prompt"}`))
	if a.finishSeq != 2 {
		t.Fatalf("a Notification must not count as a finish (finishSeq=%d)", a.finishSeq)
	}
}

// Minors round 2 (prompt-attachments review): an error reported during startup
// (e.g. hooks could not be installed) was emitted before the frontend listened,
// so the toast was lost. It is held until the frontend takes it.
func TestStartupErrorsAreHeldForTheFrontend(t *testing.T) {
	a := NewApp()
	fe := &fakeEmitter{}
	a.emitter = fe
	a.holdStartupErrors() // what startup does first
	a.reportError("hooks failed")
	if len(fe.events) != 0 {
		t.Fatalf("emitted before the UI was ready: %v", fe.events)
	}
	if got := a.TakeStartupErrors(); len(got) != 1 || got[0] != "hooks failed" {
		t.Fatalf("TakeStartupErrors = %v", got)
	}
	if got := a.TakeStartupErrors(); len(got) != 0 {
		t.Fatalf("second take = %v", got)
	}
	a.reportError("later")
	if len(fe.events) != 1 || fe.events[0] != "app:error" {
		t.Fatalf("after ready: %v", fe.events)
	}
}

// Final review I1: on darwin Wails runs OnStartup in a goroutine while the page
// loads, so the frontend's TakeStartupErrors can come first. The hold must then
// never start, or every later error is buffered for the whole session.
func TestTakeBeforeHoldNeverSwallowsErrors(t *testing.T) {
	a := NewApp()
	fe := &fakeEmitter{}
	a.emitter = fe
	a.TakeStartupErrors()
	a.holdStartupErrors()
	a.reportError("after")
	if len(fe.events) != 1 || fe.events[0] != "app:error" {
		t.Fatalf("error swallowed: %v", fe.events)
	}
}

// Bedrock Discover backfills catalog rows added before limits and
// capabilities existed: limits only where zero, capabilities refreshed.
func TestMergeBedrockMetadata(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Config{
		TmuxSession: "commander", DefaultModel: "claude-opus-5-5",
		Models: []config.Model{
			{ID: "claude-opus-5-5", Provider: config.ProviderAnthropic},
			{ID: "ergo", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
			{ID: "qwen-vl", Provider: config.ProviderBedrock, Upstream: "bedrock/qwen.qwen3-vl-235b-a22b", MaxInputTokens: 99},
			{ID: "other", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/amazon.nova-pro-v1:0"},
		},
	}
	found := []bedrock.Model{
		{Upstream: "bedrock/converse/global.amazon.ergo-1.0", MaxInputTokens: 1048576, MaxOutputTokens: 131072},
		{Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b", MaxInputTokens: 256_000, MaxOutputTokens: 8_000, Vision: true},
	}
	if err := a.mergeBedrockMetadata(found); err != nil {
		t.Fatalf("mergeBedrockMetadata: %v", err)
	}
	ergo, _ := a.cfg.Model("ergo")
	if ergo.MaxInputTokens != 1048576 || ergo.MaxOutputTokens != 131072 {
		t.Errorf("ergo limits not backfilled: %+v", ergo)
	}
	if strings.Join(ergo.Capabilities, ",") != "tools" {
		t.Errorf("ergo capabilities = %v, want [tools] (text-only)", ergo.Capabilities)
	}
	vl, _ := a.cfg.Model("qwen-vl")
	if vl.MaxInputTokens != 99 {
		t.Errorf("a stored limit was overwritten: %d", vl.MaxInputTokens)
	}
	if strings.Join(vl.Capabilities, ",") != "tools,vision" {
		t.Errorf("qwen-vl capabilities = %v", vl.Capabilities)
	}
	other, _ := a.cfg.Model("other")
	if other.MaxInputTokens != 0 || len(other.Capabilities) != 0 {
		t.Errorf("an undiscovered row changed: %+v", other)
	}
	if _, err := os.Stat(a.configPath); err != nil {
		t.Errorf("merge not persisted: %v", err)
	}
}

// ollamaMergeApp returns an App whose catalog holds the given Ollama rows
// (name -> stored MaxInputTokens) plus one Bedrock row.
func ollamaMergeApp(t *testing.T, rows map[string]int) *App {
	t.Helper()
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Config{TmuxSession: "commander", DefaultModel: "claude-opus-5-5",
		Models: []config.Model{{ID: "claude-opus-5-5", Provider: config.ProviderAnthropic},
			{ID: "ergo", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"}}}
	for name, in := range rows {
		up := config.NormalizeOllamaUpstream(name)
		a.cfg.Models = append(a.cfg.Models, config.Model{ID: config.OllamaCatalogID(up), Provider: config.ProviderOllama, Upstream: up, MaxInputTokens: in})
	}
	return a
}

func ollamaRow(t *testing.T, a *App, name string) config.Model {
	t.Helper()
	m, ok := a.cfg.Model(config.OllamaCatalogID(config.NormalizeOllamaUpstream(name)))
	if !ok {
		t.Fatalf("row %s missing", name)
	}
	return m
}

func ollamaListing(names ...string) []ollama.Model {
	out := []ollama.Model{}
	for _, n := range names {
		out = append(out, ollama.Model{ID: n})
	}
	return out
}

var glmInfo = ollama.Info{ContextLength: 1048576, Capabilities: []string{"completion", "thinking", "tools"}, ThinkingLevels: []string{"low", "high", "max"}, ThinkingDefault: "max"}

func TestRefreshOllamaBackfills(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0, "kimi-k3": 0})
	if err := a.mergeOllamaMetadata(ollamaListing("glm-5.3", "kimi-k3"), map[string]ollama.Info{"glm-5.3": glmInfo}); err != nil {
		t.Fatal(err)
	}
	m := ollamaRow(t, a, "glm-5.3")
	if m.MaxInputTokens != 1048576 || strings.Join(m.Capabilities, ",") != "completion,thinking,tools" ||
		strings.Join(m.ThinkingLevels, ",") != "low,high,max" || m.ThinkingDefault != "max" || m.Retired {
		t.Errorf("glm-5.3 not backfilled: %+v", m)
	}
	if _, err := os.Stat(a.configPath); err != nil {
		t.Errorf("not persisted: %v", err)
	}
}

func TestRefreshOllamaKeepsStoredLimit(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 99, "kimi-k3": 0})
	a.mergeOllamaMetadata(ollamaListing("glm-5.3", "kimi-k3"), map[string]ollama.Info{"glm-5.3": glmInfo})
	if m := ollamaRow(t, a, "glm-5.3"); m.MaxInputTokens != 99 || len(m.ThinkingLevels) != 3 {
		t.Errorf("stored limit overwritten or levels missing: %+v", m)
	}
}

func TestRefreshOllamaMarksRetired(t *testing.T) {
	rows := map[string]int{"glm-5.3": 0, "kimi-k3": 0, "gpt-oss:120b": 0, "deepseek-v4.1-flash": 0,
		"minimax-m2.7": 0, "mistral-large-3:675b": 0, "nemotron-3-nano:30b": 0}
	a := ollamaMergeApp(t, rows)
	if err := a.mergeOllamaMetadata(ollamaListing("glm-5.3", "kimi-k3", "gpt-oss:120b", "deepseek-v4.1-flash"), nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"minimax-m2.7", "mistral-large-3:675b", "nemotron-3-nano:30b"} {
		if !ollamaRow(t, a, n).Retired {
			t.Errorf("%s should be retired", n)
		}
	}
	if ollamaRow(t, a, "glm-5.3").Retired {
		t.Error("a listed model must not be retired")
	}
}

func TestRefreshOllamaClearsRetired(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0, "kimi-k3": 0})
	for i := range a.cfg.Models {
		a.cfg.Models[i].Retired = a.cfg.Models[i].Provider == config.ProviderOllama
	}
	a.mergeOllamaMetadata(ollamaListing("glm-5.3", "kimi-k3"), nil)
	if ollamaRow(t, a, "glm-5.3").Retired || ollamaRow(t, a, "kimi-k3").Retired {
		t.Error("models listed again must lose the retired flag")
	}
}

func TestRefreshOllamaPartialShowFailure(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0, "kimi-k3": 262144})
	for i := range a.cfg.Models {
		if a.cfg.Models[i].ID == config.OllamaCatalogID("ollama_chat/kimi-k3") {
			a.cfg.Models[i].Capabilities = []string{"tools", "vision"}
			a.cfg.Models[i].ThinkingLevels = []string{"off", "low"}
		}
	}
	a.mergeOllamaMetadata(ollamaListing("glm-5.3", "kimi-k3"), map[string]ollama.Info{"glm-5.3": glmInfo})
	k := ollamaRow(t, a, "kimi-k3")
	if k.MaxInputTokens != 262144 || strings.Join(k.Capabilities, ",") != "tools,vision" || strings.Join(k.ThinkingLevels, ",") != "off,low" || k.Retired {
		t.Errorf("a row whose show failed changed: %+v", k)
	}
}

func TestRefreshOllamaSuspiciousListing(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0, "kimi-k3": 0, "gpt-oss:120b": 0, "gemma4:31b": 0})
	err := a.mergeOllamaMetadata(ollamaListing("glm-5.3"), map[string]ollama.Info{"glm-5.3": glmInfo})
	if !errors.Is(err, errIncompleteOllamaListing) {
		t.Fatalf("err = %v, want errIncompleteOllamaListing", err)
	}
	for _, n := range []string{"kimi-k3", "gpt-oss:120b", "gemma4:31b", "glm-5.3"} {
		if m := ollamaRow(t, a, n); m.Retired || m.MaxInputTokens != 0 {
			t.Errorf("%s changed after an incomplete listing: %+v", n, m)
		}
	}
	if err := a.mergeOllamaMetadata(ollamaListing(), nil); !errors.Is(err, errIncompleteOllamaListing) {
		t.Errorf("an empty listing must count as incomplete, got %v", err)
	}
}

func TestRefreshOllamaLatestTag(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0, "kimi-k3:latest": 0})
	a.mergeOllamaMetadata(ollamaListing("glm-5.3:latest", "kimi-k3"), map[string]ollama.Info{"glm-5.3:latest": glmInfo})
	if m := ollamaRow(t, a, "glm-5.3"); m.Retired || m.MaxInputTokens != 1048576 {
		t.Errorf("glm-5.3 vs glm-5.3:latest not matched: %+v", m)
	}
	if ollamaRow(t, a, "kimi-k3:latest").Retired {
		t.Error("kimi-k3:latest vs kimi-k3 not matched")
	}
}

func TestRefreshOllamaIgnoresOtherProviders(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.3": 0})
	a.mergeOllamaMetadata(ollamaListing("glm-5.3"), map[string]ollama.Info{"glm-5.3": glmInfo})
	if m, _ := a.cfg.Model("ergo"); m.Retired || m.MaxInputTokens != 0 || len(m.ThinkingLevels) != 0 {
		t.Errorf("a Bedrock row changed: %+v", m)
	}
}

// Review fix: the incomplete-listing guard must not get stuck. A small
// catalog whose models really retired is trusted (non-empty listing), and
// rows already marked retired don't count against completeness.
func TestRefreshOllamaSmallCatalogRetires(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"glm-5.2": 0, "minimax-m2.7": 0, "kimi-k2.6": 0})
	if err := a.mergeOllamaMetadata(ollamaListing("kimi-k2.6", "glm-5.3", "deepseek-v4.1-flash"), nil); err != nil {
		t.Fatalf("a non-empty listing for a small catalog was refused: %v", err)
	}
	if !ollamaRow(t, a, "glm-5.2").Retired || !ollamaRow(t, a, "minimax-m2.7").Retired {
		t.Error("really retired rows in a small catalog must be flagged")
	}
	one := ollamaMergeApp(t, map[string]int{"minimax-m2.7": 0})
	if err := one.mergeOllamaMetadata(ollamaListing("glm-5.3"), nil); err != nil || !ollamaRow(t, one, "minimax-m2.7").Retired {
		t.Errorf("a single retired row must be flaggable: err=%v", err)
	}
}

func TestRefreshOllamaAlreadyRetiredDontBlock(t *testing.T) {
	a := ollamaMergeApp(t, map[string]int{"a1": 0, "a2": 0, "a3": 0, "a4": 0, "a5": 0, "r1": 0, "r2": 0, "r3": 0, "r4": 0, "r5": 0, "r6": 0})
	for i := range a.cfg.Models {
		if strings.HasPrefix(a.cfg.Models[i].Upstream, "ollama_chat/r") {
			a.cfg.Models[i].Retired = true
		}
	}
	// 6 of 11 rows are missing, but all 6 were already retired: the active
	// rows (a1..a4 listed, a5 newly missing) are what decide completeness.
	if err := a.mergeOllamaMetadata(ollamaListing("a1", "a2", "a3", "a4"), nil); err != nil {
		t.Fatalf("already-retired rows blocked the merge: %v", err)
	}
	if !ollamaRow(t, a, "a5").Retired {
		t.Error("a5 should be newly retired")
	}
}

// Merged anthropic models land in newest-first order, not appended after the
// older ones, and routed models keep the slots they had.
func TestMergeAnthropicOrdersNewestFirst(t *testing.T) {
	keyring.MockInit()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "config.toml")
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []config.Model{
			{ID: "claude-opus-4-8", Label: "Anthropic · Opus 4.8", Provider: config.ProviderAnthropic},
			{ID: "claude-haiku-4-5", Label: "Anthropic · Haiku 4.5", Provider: config.ProviderAnthropic},
			{ID: "glm-5.3", Label: "Ollama · glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3", KeyEnv: "OLLAMA_API_KEY"},
		},
	}
	discovered := []config.Model{
		{ID: "claude-sonnet-5-5", Label: "Anthropic · Sonnet 5.5", Provider: config.ProviderAnthropic},
		{ID: "claude-opus-5-5", Label: "Anthropic · Opus 5.5", Provider: config.ProviderAnthropic},
	}
	if err := a.mergeAnthropic(discovered, 0); err != nil {
		t.Fatalf("mergeAnthropic: %v", err)
	}
	var got []string
	for _, m := range a.cfg.Models {
		got = append(got, m.ID)
	}
	want := []string{"claude-opus-5-5", "claude-sonnet-5-5", "glm-5.3", "claude-opus-4-8", "claude-haiku-4-5"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order:\n got %v\nwant %v", got, want)
	}
}
