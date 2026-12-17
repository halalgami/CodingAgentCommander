package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localRow() Model {
	return Model{ID: LocalCatalogID("qwen3-vl:8b"), Label: "qwen3-vl:8b", Provider: ProviderOllamaLocal,
		Upstream: "ollama_chat/qwen3-vl:8b", NumCtx: 65536, LocalRoles: []string{"session", "helper"},
		LocalChecked: true}
}

func TestLocalProviderIsDefinable(t *testing.T) {
	found := false
	for _, p := range DefinableProviderTypes {
		if p == ProviderOllamaLocal {
			found = true
		}
	}
	if !found || ProviderOllamaLocal != "ollama-local" {
		t.Fatalf("ollama-local not definable: %v", DefinableProviderTypes)
	}
}

func TestResolveModelLocalBase(t *testing.T) {
	c := Config{Providers: []Provider{{Type: ProviderOllamaLocal}}}
	m := localRow()
	m.KeyEnv = "OLLAMA_API_KEY" // must never survive for a local row
	got := c.ResolveModel(m, "http://127.0.0.1:11500")
	if got.APIBase != "http://127.0.0.1:11500" || got.KeyEnv != "" {
		t.Fatalf("resolved = %q / %q", got.APIBase, got.KeyEnv)
	}
	if def := c.ResolveModel(localRow(), ""); def.APIBase != OllamaLocalDefaultBase {
		t.Fatalf("default base = %q", def.APIBase)
	}
	// A stale stored base is overridden by the runtime's.
	stale := localRow()
	stale.APIBase = "http://127.0.0.1:11434"
	if got := c.ResolveModel(stale, "http://127.0.0.1:11500"); got.APIBase != "http://127.0.0.1:11500" {
		t.Fatalf("stale base kept: %q", got.APIBase)
	}
}

func TestLocalRowsNeverPersistBase(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	m := localRow()
	m.APIBase = "http://127.0.0.1:11500"
	m.KeyEnv = "X"
	if err := Save(p, Config{Models: []Model{m}, Providers: []Provider{{Type: ProviderOllamaLocal, APIBase: "http://127.0.0.1:1"}}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "api_base") || strings.Contains(string(raw), "key_env") {
		t.Fatalf("local base or key persisted:\n%s", raw)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Models[0].NumCtx != 65536 || !c.Models[0].LocalChecked || len(c.Models[0].LocalRoles) != 2 {
		t.Fatalf("local fields lost: %+v", c.Models[0])
	}
}

func TestLocalCatalogID(t *testing.T) {
	if got := LocalCatalogID("gpt-oss:20b"); got != "local-gpt-oss:20b" || got == OllamaCatalogID("gpt-oss:20b") {
		t.Errorf("gpt-oss id = %q", got)
	}
	if got := LocalCatalogID("hf.co/o/r:Q4_K_M"); got != "local-hf.co--o--r:Q4_K_M" || strings.Contains(got, "/") {
		t.Errorf("hf id = %q", got)
	}
}

func TestContextWindowUsesNumCtx(t *testing.T) {
	m := localRow()
	m.MaxInputTokens = 262144
	if m.ContextWindow() != 65536 {
		t.Fatalf("ContextWindow = %d", m.ContextWindow())
	}
}

func TestSupportsVisionLocalNeedsHelperRole(t *testing.T) {
	m := localRow()
	m.Capabilities = []string{"vision", "tools"}
	m.LocalRoles = []string{"session"}
	if SupportsVision(m) {
		t.Error("local vision without the helper role must not count")
	}
	m.LocalRoles = []string{"helper"}
	if !SupportsVision(m) {
		t.Error("checked helper role should count")
	}
}

func TestEffortStyleLocal(t *testing.T) {
	m := localRow()
	m.ThinkingLevels = []string{"off", "on"}
	if m.EffortStyle() != EffortOllamaThink {
		t.Fatalf("style = %v", m.EffortStyle())
	}
}

func TestLaunchable(t *testing.T) {
	cloud := Model{Provider: ProviderOllama}
	if !Launchable(cloud) {
		t.Error("non-local rows are launchable")
	}
	ok := localRow()
	if !Launchable(ok) {
		t.Error("checked session row should launch")
	}
	for name, mut := range map[string]func(*Model){
		"no session role": func(m *Model) { m.LocalRoles = []string{"helper"} },
		"unchecked":       func(m *Model) { m.LocalChecked = false },
		"missing":         func(m *Model) { m.Missing = true },
		"cloud tag":       func(m *Model) { m.Upstream = "ollama_chat/gpt-oss:120b-cloud" },
		"cloud colon":     func(m *Model) { m.Upstream = "ollama_chat/kimi:cloud" },
	} {
		m := localRow()
		mut(&m)
		if Launchable(m) {
			t.Errorf("%s: launchable", name)
		}
	}
}
