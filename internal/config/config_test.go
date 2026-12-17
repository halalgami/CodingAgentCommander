package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/anthropic"
)

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadValidConfig(t *testing.T) {
	p := writeTemp(t, `
default_model = "claude-opus-4-8"

[[models]]
id = "claude-opus-4-8"
label = "Opus 4.8"
provider = "anthropic"
input_price = 15.0
output_price = 75.0

[[models]]
id = "claude-sonnet-5"
label = "Sonnet 5"
provider = "anthropic"
input_price = 3.0
output_price = 15.0
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.TmuxSession != "commander" {
		t.Errorf("TmuxSession default = %q, want commander", c.TmuxSession)
	}
	if len(c.Models) != 2 {
		t.Fatalf("got %d models, want 2", len(c.Models))
	}
	m, ok := c.Model("opus")
	if ok {
		t.Errorf("Model(\"opus\") matched by label-key unexpectedly")
	}
	m, ok = c.Model("claude-opus-4-8")
	if !ok || m.Label != "Opus 4.8" {
		t.Errorf("Model lookup failed: %+v ok=%v", m, ok)
	}
}

// Configs written before the price columns were removed still carry
// input_price/output_price. Load must ignore them rather than fail, or every
// existing install breaks on upgrade. This holds because Load never inspects
// MetaData.Undecoded — if that ever changes, this test is the alarm.
func TestLoadIgnoresRetiredPriceKeys(t *testing.T) {
	p := writeTemp(t, `
default_model = "claude-opus-5-5"

[[models]]
id = "claude-opus-5-5"
label = "Opus 5.5"
provider = "anthropic"
input_price = 5.0
output_price = 25.0
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("a config carrying the retired price keys must still load: %v", err)
	}
	m, ok := c.Model("claude-opus-5-5")
	if !ok {
		t.Fatal("model missing after load")
	}
	// The window falls back rather than inheriting anything from the dead keys.
	if got := m.ContextWindow(); got != DefaultContextWindow {
		t.Errorf("ContextWindow = %d, want the %d fallback", got, DefaultContextWindow)
	}
}

func TestLoadRejectsUnknownDefault(t *testing.T) {
	p := writeTemp(t, `
default_model = "ghost"
[[models]]
id = "claude-opus-4-8"
label = "Opus 4.8"
provider = "anthropic"
`)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for default_model not in catalog")
	}
}

func TestLoadRejectsEmptyCatalog(t *testing.T) {
	p := writeTemp(t, `default_model = "x"`)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for empty models")
	}
}

func TestRoutedModelFields(t *testing.T) {
	p := writeTemp(t, `
default_model = "claude-opus-4-8"

[[models]]
id = "claude-opus-4-8"
label = "Opus"
provider = "anthropic"

[[models]]
id = "gpt-5.5"
label = "Zen GPT-5.5"
provider = "zen"
upstream = "openai/gpt-5.5"
api_base = "https://opencode.ai/zen/v1"
key_env = "ZEN_KEY"
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	anth, _ := c.Model("claude-opus-4-8")
	if anth.IsRouted() {
		t.Error("anthropic model must not be routed")
	}
	zen, ok := c.Model("gpt-5.5")
	if !ok || !zen.IsRouted() {
		t.Fatalf("zen model missing or not routed: %+v ok=%v", zen, ok)
	}
	if zen.Upstream != "openai/gpt-5.5" || zen.APIBase != "https://opencode.ai/zen/v1" || zen.KeyEnv != "ZEN_KEY" {
		t.Errorf("routed fields wrong: %+v", zen)
	}
}

func TestCredEnvs(t *testing.T) {
	cases := []struct {
		name string
		m    Model
		want []string
	}{
		{"anthropic", Model{Provider: "anthropic"}, nil},
		{"zen", Model{Provider: "zen", KeyEnv: "ZEN_KEY"}, []string{"ZEN_KEY"}},
		{"bedrock", Model{Provider: "bedrock"}, []string{AWSAccessKeyEnv, AWSSecretKeyEnv}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.m.CredEnvs()
			if len(got) != len(tc.want) {
				t.Fatalf("CredEnvs = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("CredEnvs[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestNormalizeBedrockUpstream(t *testing.T) {
	cases := map[string]string{
		"us.anthropic.claude-sonnet-4-20250514-v1:0":         "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0",
		"bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0": "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0",
		"": "",
		// Non-Anthropic ids are pinned to Converse (LiteLLM's default route for
		// models it doesn't know crashes on Claude Code's message format).
		"us.amazon.ergo-1.0":                  "bedrock/converse/us.amazon.ergo-1.0",
		"bedrock/us.amazon.ergo-1.0":          "bedrock/converse/us.amazon.ergo-1.0",
		"converse/us.amazon.ergo-1.0":         "bedrock/converse/us.amazon.ergo-1.0",
		"bedrock/converse/us.amazon.ergo-1.0": "bedrock/converse/us.amazon.ergo-1.0",
		// An explicit route the user typed is kept.
		"bedrock/invoke/amazon.nova-pro-v1:0": "bedrock/invoke/amazon.nova-pro-v1:0",
	}
	for in, want := range cases {
		if got := NormalizeBedrockUpstream(in); got != want {
			t.Errorf("NormalizeBedrockUpstream(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPreservesThinking(t *testing.T) {
	claude := Model{Provider: "bedrock", Upstream: "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0"}
	if !claude.PreservesThinking() {
		t.Error("bedrock claude should preserve thinking")
	}
	nova := Model{Provider: "bedrock", Upstream: "bedrock/us.amazon.nova-pro-v1:0"}
	if nova.PreservesThinking() {
		t.Error("bedrock nova is not anthropic; must not preserve thinking")
	}
	zen := Model{Provider: "zen", Upstream: "openai/kimi"}
	if zen.PreservesThinking() {
		t.Error("zen must not preserve thinking")
	}
}

func TestOptionalCredEnvs(t *testing.T) {
	if got := (Model{Provider: "bedrock"}).OptionalCredEnvs(); len(got) != 1 || got[0] != AWSSessionTokenEnv {
		t.Errorf("bedrock OptionalCredEnvs = %v, want [%s]", got, AWSSessionTokenEnv)
	}
	if got := (Model{Provider: "zen", KeyEnv: "ZEN_KEY"}).OptionalCredEnvs(); got != nil {
		t.Errorf("zen OptionalCredEnvs = %v, want nil", got)
	}
}

func TestBedrockModelFields(t *testing.T) {
	p := writeTemp(t, `
default_model = "claude-opus-4-8"

[[models]]
id = "claude-opus-4-8"
label = "Opus"
provider = "anthropic"

[[models]]
id = "bedrock-sonnet"
label = "Bedrock Sonnet"
provider = "bedrock"
upstream = "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0"
region = "us-east-1"
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	m, ok := c.Model("bedrock-sonnet")
	if !ok || !m.IsRouted() {
		t.Fatalf("bedrock model missing or not routed: %+v ok=%v", m, ok)
	}
	if m.Region != "us-east-1" || m.Upstream != "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0" {
		t.Errorf("bedrock fields wrong: %+v", m)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	c := Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []Model{
			{ID: "claude-opus-4-8", Label: "Opus", Provider: "anthropic", MaxInputTokens: 1_000_000, MaxOutputTokens: 128_000},
			{ID: "kimi", Label: "Kimi", Provider: "zen", Upstream: "openai/kimi", APIBase: "https://x/v1", KeyEnv: "ZEN_KEY"},
		},
	}
	p := filepath.Join(t.TempDir(), "out.toml")
	if err := Save(p, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.TmuxSession != "commander" || got.DefaultModel != "claude-opus-4-8" || len(got.Models) != 2 {
		t.Fatalf("top-level/round-trip mismatch: %+v", got)
	}
	kimi, ok := got.Model("kimi")
	if !ok || kimi.Upstream != "openai/kimi" || kimi.KeyEnv != "ZEN_KEY" || !kimi.IsRouted() {
		t.Errorf("routed model round-trip wrong: %+v", kimi)
	}
	// native model must not carry empty routed keys after round-trip
	opus, _ := got.Model("claude-opus-4-8")
	if opus.Upstream != "" || opus.KeyEnv != "" {
		t.Errorf("native model gained routed fields: %+v", opus)
	}
}

func TestSaveRoundTripProviders(t *testing.T) {
	c := Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-4-8",
		Models: []Model{
			{ID: "claude-opus-4-8", Label: "Opus", Provider: "anthropic", MaxInputTokens: 1_000_000, MaxOutputTokens: 128_000},
		},
		Providers: []Provider{
			{Type: ProviderOpencodeGo, APIBase: ZenDefaultAPIBase},
			{Type: ProviderBedrock, Region: ""},
		},
	}
	p := filepath.Join(t.TempDir(), "out.toml")
	if err := Save(p, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	zenP, ok := got.ProviderByType(ProviderOpencodeGo)
	if !ok || zenP.APIBase != ZenDefaultAPIBase {
		t.Fatalf("opencode-go provider round-trip wrong: %+v ok=%v", zenP, ok)
	}
	bedrockP, ok := got.ProviderByType(ProviderBedrock)
	if !ok {
		t.Fatal("bedrock provider missing after round-trip")
	}
	if bedrockP.Region != "" {
		t.Errorf("bedrock provider Region = %q, want empty", bedrockP.Region)
	}
}

func TestProviderByType(t *testing.T) {
	c := Config{Providers: []Provider{{Type: ProviderOpencodeGo, APIBase: ZenDefaultAPIBase}}}
	p, ok := c.ProviderByType(ProviderOpencodeGo)
	if !ok || p.APIBase != ZenDefaultAPIBase {
		t.Fatalf("ProviderByType = %+v, %v", p, ok)
	}
	if _, ok := c.ProviderByType(ProviderBedrock); ok {
		t.Fatal("bedrock should be undefined")
	}
}

func TestLoadRejectsDuplicateAndUnknownProviders(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) string {
		p := filepath.Join(dir, "c.toml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := "[[models]]\nid = \"m\"\nprovider = \"anthropic\"\n"
	if _, err := Load(write(base + "[[providers]]\ntype = \"opencode-go\"\n[[providers]]\ntype = \"opencode-go\"\n")); err == nil {
		t.Fatal("duplicate provider type must fail")
	}
	if _, err := Load(write(base + "[[providers]]\ntype = \"nonsense\"\n")); err == nil {
		t.Fatal("unknown provider type must fail")
	}
	if _, err := Load(write(base + "[[providers]]\ntype = \"anthropic\"\n")); err == nil {
		t.Fatal("anthropic is built-in, not definable")
	}
}

func TestMigrateProvidersFromLegacyInlineModels(t *testing.T) {
	c := Config{Models: []Model{
		{ID: "kimi", Provider: ProviderOpencodeGo, Upstream: "openai/kimi-k2.7-code",
			APIBase: ZenDefaultAPIBase, KeyEnv: ZenKeyEnv},
		{ID: "br", Provider: ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-sonnet-5", Region: "us-east-1"},
	}}
	if !c.MigrateProviders() {
		t.Fatal("expected migration to synthesize providers")
	}
	if p, ok := c.ProviderByType(ProviderOpencodeGo); !ok || p.APIBase != ZenDefaultAPIBase {
		t.Fatalf("zen provider not synthesized: %+v %v", p, ok)
	}
	if p, ok := c.ProviderByType(ProviderBedrock); !ok || p.Region != "us-east-1" {
		t.Fatalf("bedrock provider not synthesized: %+v %v", p, ok)
	}
	if c.MigrateProviders() {
		t.Fatal("second run must be a no-op")
	}
}

func TestResolveModelFillsFromProvider(t *testing.T) {
	c := Config{Providers: []Provider{
		{Type: ProviderOpencodeGo, APIBase: ZenDefaultAPIBase},
		{Type: ProviderBedrock, Region: "eu-west-1"},
	}}
	m := c.ResolveModel(Model{ID: "glm", Provider: ProviderOpencodeGo, Upstream: "openai/glm-5.2"}, "")
	if m.APIBase != ZenDefaultAPIBase || m.KeyEnv != ZenKeyEnv {
		t.Fatalf("zen resolution failed: %+v", m)
	}
	// Inline legacy values win.
	m = c.ResolveModel(Model{ID: "old", Provider: ProviderOpencodeGo, APIBase: "https://other", KeyEnv: "OTHER_KEY"}, "")
	if m.APIBase != "https://other" || m.KeyEnv != "OTHER_KEY" {
		t.Fatalf("inline values must win: %+v", m)
	}
	m = c.ResolveModel(Model{ID: "br", Provider: ProviderBedrock}, "")
	if m.Region != "eu-west-1" {
		t.Fatalf("bedrock region resolution failed: %+v", m)
	}
	// Anthropic untouched.
	if got := c.ResolveModel(Model{ID: "a", Provider: ProviderAnthropic}, ""); got.KeyEnv != "" {
		t.Fatalf("anthropic must not gain creds: %+v", got)
	}
}

func TestMigrateProvidersEmptyAPIBase(t *testing.T) {
	// Test that an empty api_base is migrated to ZenDefaultAPIBase.
	c := Config{Models: []Model{
		{ID: "kimi", Provider: ProviderOpencodeGo, Upstream: "openai/kimi-k2.7-code",
			APIBase: "", KeyEnv: ZenKeyEnv},
	}}
	if !c.MigrateProviders() {
		t.Fatal("expected migration to synthesize provider for empty api_base")
	}
	p, ok := c.ProviderByType(ProviderOpencodeGo)
	if !ok {
		t.Fatal("zen provider not synthesized")
	}
	if p.APIBase != ZenDefaultAPIBase {
		t.Errorf("zen provider APIBase = %q, want %q", p.APIBase, ZenDefaultAPIBase)
	}
}

func TestLoadInvokesMigrateProviders(t *testing.T) {
	// Test that Load actually invokes MigrateProviders by loading a legacy TOML
	// with inline api_base/key_env and verifying a provider is synthesized.
	p := writeTemp(t, `
default_model = "claude-opus-4-8"

[[models]]
id = "claude-opus-4-8"
label = "Opus"
provider = "anthropic"

[[models]]
id = "kimi"
label = "Kimi"
provider = "opencode-go"
upstream = "openai/kimi-k2.7-code"
api_base = "https://opencode.ai/zen/go/v1"
key_env = "ZEN_KEY"
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// After Load, MigrateProviders should have been called, synthesizing a provider.
	prov, ok := c.ProviderByType(ProviderOpencodeGo)
	if !ok {
		t.Fatal("zen provider not synthesized by Load")
	}
	if prov.APIBase != "https://opencode.ai/zen/go/v1" {
		t.Errorf("zen provider APIBase = %q, want %q", prov.APIBase, "https://opencode.ai/zen/go/v1")
	}
	// The model should still be in the catalog.
	kimi, ok := c.Model("kimi")
	if !ok {
		t.Fatal("kimi model not found after Load")
	}
	if kimi.Provider != ProviderOpencodeGo || kimi.Upstream != "openai/kimi-k2.7-code" {
		t.Errorf("kimi model wrong after Load: %+v", kimi)
	}
}

// The first-run catalog and the anthropic package must not drift apart: Default
// used to carry its own hand-written list, which is how the picker ended up two
// releases behind.
func TestDefaultComesFromTheAnthropicCatalog(t *testing.T) {
	c := Default()
	if c.DefaultModel != anthropic.DefaultID {
		t.Errorf("DefaultModel = %q, want %q", c.DefaultModel, anthropic.DefaultID)
	}
	if _, ok := c.Model(c.DefaultModel); !ok {
		t.Errorf("default_model %q missing from the catalog; Load would reject this config", c.DefaultModel)
	}
	if c.AnthropicCatalogRev != anthropic.CatalogRev {
		t.Errorf("AnthropicCatalogRev = %d, want %d; a fresh config would merge again on first launch",
			c.AnthropicCatalogRev, anthropic.CatalogRev)
	}
	if len(c.Models) != len(anthropic.Catalog()) {
		t.Errorf("Default has %d models, catalog has %d", len(c.Models), len(anthropic.Catalog()))
	}
	for _, m := range c.Models {
		if m.Provider != ProviderAnthropic {
			t.Errorf("%s provider = %q, want %q", m.ID, m.Provider, ProviderAnthropic)
		}
		if m.IsRouted() {
			t.Errorf("%s is native but reports routed", m.ID)
		}
	}
}

// The catalog revision must survive a Save/Load round trip. It is a bare
// top-level key sharing a document with arrays of tables, and TOML binds a bare
// key to whatever table precedes it — emitted after [[models]] it would decode
// into a Model and be lost, leaving the revision at 0 so every launch re-merged
// and rewrote the file, resurrecting models the user deleted. The suite would
// have stayed green: nothing else reads the field back off disk.
func TestCatalogRevSurvivesSaveLoad(t *testing.T) {
	c := Default()
	c.Providers = []Provider{{Type: ProviderOpencodeGo, APIBase: ZenDefaultAPIBase}}
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(p, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.AnthropicCatalogRev != c.AnthropicCatalogRev {
		body, _ := os.ReadFile(p)
		t.Fatalf("anthropic_catalog_rev = %d after round trip, want %d\n--- written ---\n%s",
			got.AnthropicCatalogRev, c.AnthropicCatalogRev, body)
	}
	if len(got.Models) != len(c.Models) || len(got.Providers) != len(c.Providers) {
		t.Errorf("round trip lost entries: %d models, %d providers", len(got.Models), len(got.Providers))
	}
	// The key must be emitted before the first array of tables, or the round trip
	// above only passes by accident of ordering.
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	rev, table := strings.Index(text, "anthropic_catalog_rev"), strings.Index(text, "[[")
	if rev == -1 {
		t.Fatal("anthropic_catalog_rev not written at all")
	}
	if table != -1 && rev > table {
		t.Errorf("anthropic_catalog_rev is emitted after the first table, so it belongs to that table:\n%s", text)
	}
}

func TestOllamaUpstreamAndID(t *testing.T) {
	cases := []struct{ in, upstream, id string }{
		{"glm-5.3", "ollama_chat/glm-5.3", "ollama-glm-5.3"},
		{"gpt-oss:120b", "ollama_chat/gpt-oss:120b", "ollama-gpt-oss:120b"},
		// Already-prefixed input is left alone, so normalizing twice is safe.
		{"ollama_chat/glm-5.3", "ollama_chat/glm-5.3", "ollama-glm-5.3"},
	}
	for _, c := range cases {
		up := NormalizeOllamaUpstream(c.in)
		if up != c.upstream {
			t.Errorf("NormalizeOllamaUpstream(%q) = %q, want %q", c.in, up, c.upstream)
		}
		if got := OllamaCatalogID(up); got != c.id {
			t.Errorf("OllamaCatalogID(%q) = %q, want %q", up, got, c.id)
		}
	}
	if got := NormalizeOllamaUpstream(""); got != "" {
		t.Errorf("empty upstream must stay empty, got %q", got)
	}
}

func TestResolveModelOllama(t *testing.T) {
	c := Config{Providers: []Provider{{Type: ProviderOllama, APIBase: OllamaDefaultAPIBase}}}
	m := c.ResolveModel(Model{ID: "ollama-glm-5.3", Provider: ProviderOllama, Upstream: "ollama_chat/glm-5.3"}, "")
	if m.APIBase != OllamaDefaultAPIBase {
		t.Errorf("APIBase = %q, want %q", m.APIBase, OllamaDefaultAPIBase)
	}
	if m.KeyEnv != OllamaKeyEnv {
		t.Errorf("KeyEnv = %q, want %q", m.KeyEnv, OllamaKeyEnv)
	}
	if got := m.CredEnvs(); len(got) != 1 || got[0] != OllamaKeyEnv {
		t.Errorf("CredEnvs = %v, want [%s]", got, OllamaKeyEnv)
	}
	// Thinking is stripped for Ollama: only Bedrock Claude preserves it.
	if m.PreservesThinking() {
		t.Error("Ollama must not preserve thinking")
	}
}

func TestResolveModelOllamaFallsBackToDefaultBase(t *testing.T) {
	// A provider entry written before the base was defaulted, or hand-edited
	// empty, must still resolve to a usable endpoint.
	c := Config{Providers: []Provider{{Type: ProviderOllama}}}
	m := c.ResolveModel(Model{ID: "ollama-glm-5.3", Provider: ProviderOllama}, "")
	if m.APIBase != OllamaDefaultAPIBase {
		t.Errorf("APIBase = %q, want %q", m.APIBase, OllamaDefaultAPIBase)
	}
}

func TestContextWindow(t *testing.T) {
	native := Model{Provider: ProviderAnthropic, MaxInputTokens: 1_000_000}
	if got := native.ContextWindow(); got != 1_000_000 {
		t.Errorf("a model reporting its window must use it: got %d", got)
	}
	// Routed providers list no limits, and hand-added models have none either.
	// Those must still produce a usable divisor for the session meter.
	for _, m := range []Model{
		{Provider: ProviderOllama},
		{Provider: ProviderOpencodeGo},
		{Provider: ProviderBedrock},
	} {
		if got := m.ContextWindow(); got != DefaultContextWindow {
			t.Errorf("%s window = %d, want the %d fallback", m.Provider, got, DefaultContextWindow)
		}
	}
}

// The native catalog is the one source that does know its limits; losing them
// in the hand-off to config would silently restore the old fixed-window meter.
func TestAnthropicModelsCarryTokenLimits(t *testing.T) {
	for _, m := range AnthropicModels() {
		if m.MaxInputTokens <= 0 || m.MaxOutputTokens <= 0 {
			t.Errorf("%s lost its limits converting from the anthropic catalog: %+v", m.ID, m)
		}
		if m.Provider != ProviderAnthropic {
			t.Errorf("%s provider = %q, want %q", m.ID, m.Provider, ProviderAnthropic)
		}
	}
	if len(AnthropicModels()) != len(anthropic.Catalog()) {
		t.Errorf("AnthropicModels dropped entries: %d vs %d", len(AnthropicModels()), len(anthropic.Catalog()))
	}
}

func TestLoadAcceptsOllamaProvider(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	body := `
default_model = "ollama-glm-5.3"

[[models]]
id = "ollama-glm-5.3"
label = "Ollama · glm-5.3"
provider = "ollama-cloud"
upstream = "ollama_chat/glm-5.3"

[[providers]]
type = "ollama-cloud"
api_base = "https://ollama.com"
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, ok := c.ProviderByType(ProviderOllama)
	if !ok || p.APIBase != "https://ollama.com" {
		t.Fatalf("provider = %+v, %v", p, ok)
	}
}

func TestAutoContinueDefaultAndRoundTrip(t *testing.T) {
	native := Model{ID: "claude-opus-5-5", Provider: ProviderAnthropic}
	routed := Model{ID: "glm", Provider: "ollama-cloud"}
	if native.AutoContinueOn() || !routed.AutoContinueOn() {
		t.Fatalf("defaults: native %v routed %v", native.AutoContinueOn(), routed.AutoContinueOn())
	}
	off, on := false, true
	routed.AutoContinue, native.AutoContinue = &off, &on
	if !native.AutoContinueOn() || routed.AutoContinueOn() {
		t.Fatal("explicit values not honoured")
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "c.toml")
	c := Config{Models: []Model{{ID: "a", Provider: "ollama-cloud"}, {ID: "b", Provider: "ollama-cloud", AutoContinue: &off}}}
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if n := strings.Count(string(b), "auto_continue"); n != 1 {
		t.Fatalf("auto_continue written %d times, want 1 (unset omitted):\n%s", n, b)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Models[0].AutoContinue != nil || got.Models[1].AutoContinue == nil || *got.Models[1].AutoContinue {
		t.Fatalf("round trip: %+v", got.Models)
	}
}

func TestEffortStyle(t *testing.T) {
	cases := []struct {
		m    Model
		want EffortStyle
	}{
		{Model{ID: "e", Provider: ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"}, EffortReasoningObject},
		{Model{ID: "g", Provider: ProviderBedrock, Upstream: "bedrock/converse/global.amazon.ergo-1.0"}, EffortReasoningObject},
		{Model{ID: "c", Provider: ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-opus-5-5"}, EffortNone},
		{Model{ID: "x", Provider: ProviderBedrock, Upstream: "bedrock/openai.gpt-oss-120b-1:0"}, EffortReasoningEffortField},
		{Model{ID: "q", Provider: ProviderBedrock, Upstream: "bedrock/qwen.qwen3-coder-30b-a3b-v1:0"}, EffortNone},
		{Model{ID: "n", Provider: ProviderBedrock, Upstream: "bedrock/converse/amazon.nova-pro-v1:0"}, EffortNone},
		{Model{ID: "o", Provider: ProviderOllama, Upstream: "ollama_chat/glm-5.3"}, EffortNone}, // levels unknown until Discover
		{Model{ID: "o2", Provider: ProviderOllama, Upstream: "ollama_chat/glm-5.3", ThinkingLevels: []string{"low", "high", "max"}}, EffortOllamaThink},
		{Model{ID: "claude-opus-5-5", Provider: ProviderAnthropic}, EffortNone},
	}
	for _, c := range cases {
		if got := c.m.EffortStyle(); got != c.want {
			t.Errorf("%s (%s) EffortStyle = %q, want %q", c.m.ID, c.m.Upstream, got, c.want)
		}
	}
}

func TestBedrockBaseID(t *testing.T) {
	cases := map[string]string{
		"bedrock/converse/us.amazon.ergo-1.0":      "amazon.ergo-1.0",
		"bedrock/converse/global.amazon.ergo-1.0":  "amazon.ergo-1.0",
		"us.amazon.ergo-1.0":                       "amazon.ergo-1.0",
		"bedrock/us.anthropic.claude-opus-5-5":     "anthropic.claude-opus-5-5",
		"bedrock/openai.gpt-oss-120b-1:0":          "openai.gpt-oss-120b-1:0",
		"bedrock/invoke/apac.amazon.nova-pro-v1:0": "amazon.nova-pro-v1:0",
	}
	for in, want := range cases {
		if got := BedrockBaseID(in); got != want {
			t.Errorf("BedrockBaseID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKnownBedrockLimits(t *testing.T) {
	cases := []struct {
		upstream string
		in, out  int
		ok       bool
	}{
		{"bedrock/converse/us.amazon.ergo-1.0", 1048576, 131072, true},
		{"bedrock/converse/global.amazon.ergo-1.0", 1048576, 131072, true},
		{"us.amazon.ergo-1.0", 1048576, 131072, true},
		// Bedrock Claude takes the native catalog's figures.
		{"bedrock/us.anthropic.claude-opus-5-5", 1_000_000, 128_000, true},
		// Model cards (conservative reading of "K").
		{"bedrock/mistral.mistral-large-3-675b-instruct", 256_000, 32_000, true},
		{"bedrock/openai.gpt-oss-120b-1:0", 128_000, 16_000, true},
		{"bedrock/qwen.qwen3-vl-235b-a22b", 256_000, 8_000, true},
		{"bedrock/qwen.qwen3-coder-30b-a3b-v1:0", 256_000, 16_000, true},
		{"bedrock/qwen.unknown-x", 0, 0, false},
		{"bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0", 0, 0, false},
	}
	for _, c := range cases {
		in, out, ok := KnownBedrockLimits(c.upstream)
		if in != c.in || out != c.out || ok != c.ok {
			t.Errorf("KnownBedrockLimits(%q) = (%d, %d, %v), want (%d, %d, %v)", c.upstream, in, out, ok, c.in, c.out, c.ok)
		}
	}
}

func TestContextWindowKnownBedrockFallback(t *testing.T) {
	ergo := Model{Provider: ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"}
	if got := ergo.ContextWindow(); got != 1048576 {
		t.Errorf("Ergo with no stored limit = %d, want 1048576 from the table", got)
	}
	unknown := Model{Provider: ProviderBedrock, Upstream: "bedrock/qwen.unknown-x"}
	if got := unknown.ContextWindow(); got != 128_000 {
		t.Errorf("unknown Bedrock = %d, want the 128000 default", got)
	}
	explicit := Model{Provider: ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0", MaxInputTokens: 500_000}
	if got := explicit.ContextWindow(); got != 500_000 {
		t.Errorf("a stored limit must win: got %d", got)
	}
}

func TestConfigRoundTripProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	off := SearchOff
	in := Config{
		TmuxSession:    "s",
		DefaultProfile: "mine",
		Models:         []Model{{ID: "m", Label: "M", Provider: ProviderAnthropic}},
		Profiles: []Profile{{
			ID: "mine", Name: "Mine", ImageText: WhereMac, PDF: WhereOff,
			ImageHelper: Helper{Provider: ProviderOllama, Model: "ollama-kimi-k3"}, HelperOnlyLowText: true,
			Search: SearchOllama, Reasoning: ReasoningFollow, AWSGuard: true,
			Overrides: []Override{{Model: "m", Search: &off}},
		}},
	}
	if err := Save(path, in); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.DefaultProfile != "mine" || len(got.Profiles) != 1 {
		t.Fatalf("got %+v", got)
	}
	p := got.Profiles[0]
	if p.ImageHelper.Model != "ollama-kimi-k3" || p.PDF != WhereOff || !p.AWSGuard || len(p.Overrides) != 1 ||
		p.Overrides[0].Search == nil || *p.Overrides[0].Search != SearchOff || p.Overrides[0].PDF != nil {
		t.Errorf("profile round trip: %+v", p)
	}
}

func TestSupportsVision(t *testing.T) {
	cases := []struct {
		m    Model
		want bool
	}{
		{Model{Provider: ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-opus-5-5"}, true},
		{Model{Provider: ProviderBedrock, Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b", Capabilities: []string{"tools", "vision"}}, true},
		{Model{Provider: ProviderBedrock, Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b"}, false}, // unknown = no: OCR is the safe side
		{Model{Provider: ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0", Capabilities: []string{"tools"}}, false},
		{Model{Provider: ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"completion", "tools", "vision"}}, true},
		{Model{Provider: ProviderOllama, Upstream: "ollama_chat/glm-5.3", Capabilities: []string{"completion", "tools"}}, false},
		{Model{Provider: ProviderOpencodeGo, Upstream: "openai/x"}, false},
	}
	for _, c := range cases {
		if got := SupportsVision(c.m); got != c.want {
			t.Errorf("SupportsVision(%s %v) = %v, want %v", c.m.Upstream, c.m.Capabilities, got, c.want)
		}
	}
}

func TestSupportsPDF(t *testing.T) {
	if !SupportsPDF(Model{Provider: ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-sonnet-5-5"}) {
		t.Error("Bedrock Claude reads PDFs")
	}
	for _, m := range []Model{
		{Provider: ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
		{Provider: ProviderBedrock, Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b", Capabilities: []string{"vision"}},
		{Provider: ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"vision"}},
	} {
		if SupportsPDF(m) {
			t.Errorf("SupportsPDF(%s) = true", m.Upstream)
		}
	}
}
