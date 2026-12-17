// Package config loads the Commander model catalog from layered TOML.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/halalgami/CodingAgentCommander/internal/anthropic"
)

// Model is one selectable LLM in the catalog.
//
// There are no price columns. Every provider but native Anthropic already
// carried none, and the native ones were a hand-maintained table that went
// stale between releases and quoted dollars for sessions billed by
// subscription. Token limits replaced them: unlike price, the upstream actually
// reports those, and the context window is what the session meter needs.
//
// Dropping the old input_price/output_price keys is safe for configs already on
// disk — Load does not check MetaData.Undecoded, so unknown keys are ignored.
type Model struct {
	ID       string `toml:"id"`       // value passed as ANTHROPIC_MODEL
	Label    string `toml:"label"`    // human display name
	Provider string `toml:"provider"` // "anthropic" (native); "opencode-go"/"bedrock"/... routed
	// MaxInputTokens is the context window, used to band session fullness.
	// Zero means unknown, which falls back to DefaultContextWindow.
	MaxInputTokens int `toml:"max_input_tokens,omitempty"`
	// MaxOutputTokens is the per-response ceiling. Informational.
	MaxOutputTokens int `toml:"max_output_tokens,omitempty"`
	// Capabilities the upstream reports for the model ("tools", "vision",
	// "thinking"). Empty means unknown: nothing is assumed missing.
	Capabilities []string `toml:"capabilities,omitempty"`
	// ThinkingLevels the model publishes, normalised ("off", "on", "low",
	// "high", ...), and its default; empty when none is published (Ollama).
	ThinkingLevels  []string `toml:"thinking_levels,omitempty"`
	ThinkingDefault string   `toml:"thinking_default,omitempty"`
	// Retired: the provider didn't list the model at the last complete
	// Discover. Launch warns; Discover clears it if the model returns.
	Retired  bool   `toml:"retired,omitempty"`
	KeyEnv   string `toml:"key_env,omitempty"`  // env var LiteLLM reads: api_key: os.environ/<KeyEnv>
	Upstream string `toml:"upstream,omitempty"` // LiteLLM model string, e.g. "openai/gpt-5.5" or "bedrock/us.anthropic.claude-..."
	APIBase  string `toml:"api_base,omitempty"` // upstream base URL for routed models
	Region   string `toml:"region,omitempty"`   // AWS region for bedrock models (not a secret)
	// AutoContinue: nudge the model when it ends a turn right after announcing
	// a step. nil = default (on for routed models, off for native Anthropic).
	AutoContinue *bool `toml:"auto_continue,omitempty"`

	// Ollama on this machine (provider ollama-local) only. NumCtx is the
	// context chosen at install, sent as num_ctx and used as the window.
	NumCtx int `toml:"num_ctx,omitempty"`
	// LocalRoles are what qualification proved: "session", "helper".
	LocalRoles []string `toml:"local_roles,omitempty"`
	// LocalChecked: qualification has run. Unchecked rows are never offered.
	LocalChecked bool   `toml:"local_checked,omitempty"`
	LocalFail    string `toml:"local_fail,omitempty"` // why a check failed
	LocalDigest  string `toml:"local_digest,omitempty"`
	LocalSize    int64  `toml:"local_size,omitempty"`
	// LocalKVPerToken is the KV cache per token of context (bytes), from the
	// model's architecture: the memory warning adds it times NumCtx.
	LocalKVPerToken int64 `toml:"local_kv_per_token,omitempty"`
	// LocalSource: "library:<name>" or "hf:<repo>:<quant>".
	LocalSource string `toml:"local_source,omitempty"`
	// Missing: no longer listed by the local runtime (removed outside).
	Missing bool `toml:"missing,omitempty"`
}

// LocalSettings are the user's choices for Ollama on this machine.
type LocalSettings struct {
	// StartWithoutAsking: start the user's own Ollama when a local model is
	// needed, without the first-time question (owner decision, 2026-12-13:
	// ask the first time, with "Don't ask again").
	StartWithoutAsking bool `toml:"start_without_asking,omitempty"`
}

// HasLocalRole reports whether qualification gave the row this role.
func (m Model) HasLocalRole(role string) bool {
	for _, r := range m.LocalRoles {
		if r == role {
			return true
		}
	}
	return false
}

// IsOllamaCloudTag reports an Ollama tag the local daemon forwards to
// ollama.com (":cloud" or "-cloud" suffix). Such a model is not local.
func IsOllamaCloudTag(name string) bool {
	name = strings.TrimPrefix(name, OllamaUpstreamPrefix)
	return strings.HasSuffix(name, ":cloud") || strings.HasSuffix(name, "-cloud")
}

// Launchable reports whether a model may start a session. Only ollama-local
// rows can be refused: they need the session role from a completed check, and
// must still be on this machine and not a cloud model behind the daemon.
func Launchable(m Model) bool {
	if m.Provider != ProviderOllamaLocal {
		return true
	}
	return m.LocalChecked && !m.Missing && m.HasLocalRole("session") && !IsOllamaCloudTag(m.Upstream)
}

// DefaultContextWindow is the window assumed for a model whose limits are not
// known — no stored limit, no table entry. 128k: an Ollama gpt-oss model has a
// 131,072 window and Bedrock gpt-oss-120b 128K, so the earlier 200k was no
// longer the smallest window in use. Erring low means the meter reads fuller
// than it is and Claude Code compacts early, never that a session overflows.
const DefaultContextWindow = 128_000

// ContextWindow is the model's usable input window: the stored limit, else a
// known Bedrock limit, else the fallback.
func (m Model) ContextWindow() int {
	if m.NumCtx > 0 {
		return m.NumCtx
	}
	if m.MaxInputTokens > 0 {
		return m.MaxInputTokens
	}
	if m.Provider == ProviderBedrock {
		if in, _, ok := KnownBedrockLimits(m.Upstream); ok {
			return in
		}
	}
	return DefaultContextWindow
}

// bedrockKnownLimits are Bedrock model limits from AWS model cards, keyed by
// base model id: {context, max output}. Cards state most limits as "256K" or
// "16K"; those are read conservatively as thousands (256K -> 256,000), so an
// error can only make compaction earlier. Exact figures are used where the card
// gives them. Never estimate: a model without a card figure stays out.
var bedrockKnownLimits = map[string][2]int{
	// docs.aws.amazon.com/bedrock/latest/userguide/model-card-amazon-ergo-1-0.html ("1M tokens", "128K tokens (131,072)"; 1,048,576 per AWS's tool configs)
	"amazon.ergo-1.0": {1048576, 131072},
	// .../model-card-mistral-ai-mistral-large-3.html: 256K / 32K
	"mistral.mistral-large-3-675b-instruct": {256_000, 32_000},
	// .../model-card-openai-gpt-oss-120b.html: 128K / 16K
	"openai.gpt-oss-120b-1:0": {128_000, 16_000},
	// .../model-card-qwen-qwen3-vl-235b-a22b.html: 256K / 8K
	"qwen.qwen3-vl-235b-a22b": {256_000, 8_000},
	// .../model-card-qwen-qwen3-coder-30b-a3b-instruct.html: 256K / 16K
	"qwen.qwen3-coder-30b-a3b-v1:0": {256_000, 16_000},
}

// bedrockGeos are cross-region inference-profile prefixes.
var bedrockGeos = []string{"us-gov.", "us.", "eu.", "apac.", "global."}

// BedrockBaseID reduces a Bedrock upstream ("bedrock/converse/us.amazon.ergo-1.0")
// or profile id to its foundation-model id ("amazon.ergo-1.0").
func BedrockBaseID(upstream string) string {
	rest := strings.TrimPrefix(upstream, "bedrock/")
	for _, r := range bedrockRoutes {
		if after, ok := strings.CutPrefix(rest, r); ok {
			rest = after
			break
		}
	}
	for _, g := range bedrockGeos {
		if after, ok := strings.CutPrefix(rest, g); ok {
			return after
		}
	}
	return rest
}

// KnownBedrockLimits returns the context and max output for a Bedrock model:
// from bedrockKnownLimits, or for Anthropic models from the native catalog
// ("anthropic.claude-opus-5-5" -> "claude-opus-5-5").
func KnownBedrockLimits(upstream string) (in, out int, ok bool) {
	base := BedrockBaseID(upstream)
	if l, found := bedrockKnownLimits[base]; found {
		return l[0], l[1], true
	}
	if id, isClaude := strings.CutPrefix(base, "anthropic."); isClaude {
		for _, m := range anthropic.Catalog() {
			if m.ID == id && m.MaxInputTokens > 0 {
				return m.MaxInputTokens, m.MaxOutputTokens, true
			}
		}
	}
	return 0, 0, false
}

// Provider names. "anthropic" is native (subscription OAuth, no proxy); every
// other value is routed through the local LiteLLM proxy.
const (
	ProviderAnthropic = "anthropic"
	ProviderBedrock   = "bedrock"
)

// ProviderOpencodeGo is the OpenCode Zen/Go gateway (OpenAI-compatible, routed).
const ProviderOpencodeGo = "opencode-go"

// ProviderOllama is Ollama Cloud (routed through LiteLLM's ollama_chat provider).
const ProviderOllama = "ollama-cloud"

// ProviderOllamaLocal is Ollama on this machine: the same ollama_chat path,
// with a loopback base resolved from the running runtime (never stored) and
// no key.
const ProviderOllamaLocal = "ollama-local"

const (
	// OllamaLocalDefaultBase is used until the runtime reports its own base.
	OllamaLocalDefaultBase = "http://127.0.0.1:11434"
	// LocalAPIKey is the literal api_key of every local LiteLLM entry. It is
	// not a secret: it exists so LiteLLM's ollama_chat never falls back to the
	// OLLAMA_API_KEY env (the Ollama Cloud key) for a local request.
	LocalAPIKey = "ollama-local"
)

// LocalCatalogID is the catalog id of a local model: "local-" + the Ollama
// name with "/" as "--" (the id is LiteLLM's model_name, where a slash would
// parse as a provider prefix). Distinct from OllamaCatalogID's "ollama-".
func LocalCatalogID(name string) string {
	return "local-" + strings.ReplaceAll(strings.TrimPrefix(name, OllamaUpstreamPrefix), "/", "--")
}

// Type-level credential constants for definable providers. The key itself
// lives in the OS keychain under this ref; only endpoint/region metadata is
// stored in TOML.
const (
	ZenKeyEnv         = "ZEN_KEY"
	ZenDefaultAPIBase = "https://opencode.ai/zen/go/v1"

	OllamaKeyEnv = "OLLAMA_API_KEY"
	// OllamaDefaultAPIBase is the BARE ORIGIN on purpose. LiteLLM's ollama_chat
	// provider builds "{api_base}/api/chat", so a "/v1" or "/api" suffix here
	// yields https://ollama.com/v1/api/chat — a 404 at the first turn.
	OllamaDefaultAPIBase = "https://ollama.com"
	// OllamaUpstreamPrefix is LiteLLM's provider prefix. Not "ollama/": that
	// provider's validate_environment is a stub that never sends the bearer
	// token, so it cannot reach the cloud host at all.
	OllamaUpstreamPrefix = "ollama_chat/"
)

// Provider is a user-defined upstream a model can route through. Anthropic is
// built-in (subscription OAuth) and never appears here.
type Provider struct {
	Type    string `toml:"type"`               // ProviderOpencodeGo | ProviderBedrock | ProviderOllama
	APIBase string `toml:"api_base,omitempty"` // opencode-go endpoint
	Region  string `toml:"region,omitempty"`   // bedrock default region
}

// DefinableProviderTypes are the provider types a user may add.
var DefinableProviderTypes = []string{ProviderOpencodeGo, ProviderBedrock, ProviderOllama, ProviderOllamaLocal}

// ProviderByType returns the defined provider entry of the given type.
func (c Config) ProviderByType(t string) (Provider, bool) {
	for _, p := range c.Providers {
		if p.Type == t {
			return p, true
		}
	}
	return Provider{}, false
}

// MigrateProviders synthesizes [[providers]] entries from legacy configs whose
// models carry inline api_base/key_env/region. First matching model wins.
// Returns true if the config changed (caller may persist).
func (c *Config) MigrateProviders() bool {
	changed := false
	for _, m := range c.Models {
		switch m.Provider {
		case ProviderOpencodeGo:
			if _, ok := c.ProviderByType(ProviderOpencodeGo); !ok {
				base := m.APIBase
				if base == "" {
					base = ZenDefaultAPIBase
				}
				c.Providers = append(c.Providers, Provider{Type: ProviderOpencodeGo, APIBase: base})
				changed = true
			}
		case ProviderBedrock:
			if _, ok := c.ProviderByType(ProviderBedrock); !ok {
				c.Providers = append(c.Providers, Provider{Type: ProviderBedrock, Region: m.Region})
				changed = true
			}
		}
	}
	return changed
}

// ResolveModel fills a model's empty provider-supplied fields (KeyEnv, APIBase,
// Region) from its provider entry. Inline values from legacy configs win.
// Launch/router/creds code paths consume resolved models only.
//
// localBase is the running local runtime's base ("" = not known yet). An
// ollama-local row always takes it (or the default): its base is never stored,
// because the runtime's port can change between runs.
func (c Config) ResolveModel(m Model, localBase string) Model {
	switch m.Provider {
	case ProviderOllamaLocal:
		m.APIBase = localBase
		if m.APIBase == "" {
			m.APIBase = OllamaLocalDefaultBase
		}
		m.KeyEnv = ""
	case ProviderOpencodeGo:
		p, ok := c.ProviderByType(ProviderOpencodeGo)
		if m.APIBase == "" && ok {
			m.APIBase = p.APIBase
		}
		if m.KeyEnv == "" {
			m.KeyEnv = ZenKeyEnv
		}
	case ProviderBedrock:
		if p, ok := c.ProviderByType(ProviderBedrock); ok && m.Region == "" {
			m.Region = p.Region
		}
	case ProviderOllama:
		if m.APIBase == "" {
			if p, ok := c.ProviderByType(ProviderOllama); ok {
				m.APIBase = p.APIBase
			}
		}
		if m.APIBase == "" {
			m.APIBase = OllamaDefaultAPIBase
		}
		if m.KeyEnv == "" {
			m.KeyEnv = OllamaKeyEnv
		}
	}
	return m
}

// Well-known keychain refs shared by all AWS Bedrock models (one AWS account).
// The region is per-model config, not a secret, so it is not stored here.
// AWSSessionTokenEnv is optional — set only for temporary/STS credentials.
const (
	AWSAccessKeyEnv    = "AWS_ACCESS_KEY_ID"
	AWSSecretKeyEnv    = "AWS_SECRET_ACCESS_KEY"
	AWSSessionTokenEnv = "AWS_SESSION_TOKEN"
)

// CredEnvs returns the keychain refs a model REQUIRES before it can launch.
// Native anthropic needs none (subscription OAuth). Bedrock needs an AWS access
// key + secret. Every other routed provider needs its single KeyEnv.
func (m Model) CredEnvs() []string {
	switch m.Provider {
	case ProviderAnthropic:
		return nil
	case ProviderBedrock:
		return []string{AWSAccessKeyEnv, AWSSecretKeyEnv}
	default:
		if m.KeyEnv == "" {
			return nil
		}
		return []string{m.KeyEnv}
	}
}

// OptionalCredEnvs returns keychain refs a model can use if present but does not
// require. Bedrock accepts an AWS session token for temporary/STS credentials
// (SSO, assumed roles); its absence means long-lived keys.
func (m Model) OptionalCredEnvs() []string {
	if m.Provider == ProviderBedrock {
		return []string{AWSSessionTokenEnv}
	}
	return nil
}

// PreservesThinking reports whether a routed model should NOT have its
// extended-thinking blocks stripped by the proxy hook. Bedrock Claude speaks
// Anthropic thinking natively (via Converse), so stripping would needlessly
// disable its best coding mode. Non-anthropic open-weight upstreams still need
// the strip (see router.HookSource).
func (m Model) PreservesThinking() bool {
	return m.Provider == ProviderBedrock && strings.Contains(m.Upstream, "anthropic")
}

// EffortStyle says how a routed model takes Claude Code's effort level, which
// Claude Code sends as output_config.effort on every request to a custom id.
type EffortStyle string

const (
	// EffortNone: the hook drops effort and thinking (the default for routed models).
	EffortNone EffortStyle = ""
	// EffortReasoningObject: Bedrock Converse additionalModelRequestFields
	// reasoning: {effort, summary}. Validated upstream: an unknown level is a 400.
	EffortReasoningObject EffortStyle = "reasoning-object"
	// EffortReasoningEffortField: Bedrock Converse additionalModelRequestFields
	// reasoning_effort (LiteLLM forwards it for gpt-oss).
	EffortReasoningEffortField EffortStyle = "reasoning-effort"
	// EffortOllamaThink: Ollama's per-request `think` field.
	EffortOllamaThink EffortStyle = "ollama-think"
)

// bedrockEffortStyles maps a Bedrock model-id fragment to its effort style.
// An entry needs evidence that the model validates the field (a bogus value
// is rejected), not just that it accepts it.
var bedrockEffortStyles = map[string]EffortStyle{
	"amazon.ergo": EffortReasoningObject, // reasoning.effort none/bogus -> 400, 2026-12-03
	// gpt-oss: reasoning_effort honoured (3 runs, low 142-249 vs high 2510-4728
	// output tokens, 2026-12-03). A bogus value is rejected by Bedrock's shared
	// schema for every open-weight model, so rejection alone proved nothing;
	// Qwen and Mistral showed no reasoning to control and have no entry.
	"openai.gpt-oss": EffortReasoningEffortField,
}

// EffortStyle reports how this model takes Claude Code's effort level.
func (m Model) EffortStyle() EffortStyle {
	if !m.IsRouted() {
		return EffortNone
	}
	if m.Provider == ProviderOllama || m.Provider == ProviderOllamaLocal {
		// Known only after Discover recorded the model's published levels.
		if len(m.ThinkingLevels) > 0 {
			return EffortOllamaThink
		}
		return EffortNone
	}
	if m.Provider != ProviderBedrock {
		return EffortNone
	}
	for frag, st := range bedrockEffortStyles {
		if strings.Contains(m.Upstream, frag) {
			return st
		}
	}
	return EffortNone
}

// BandByContext and Unpriced are gone along with the price columns. Every
// session now bands by context fullness, so there is no longer a choice to
// make: the two helpers existed to pick between a dollar meter and a context
// meter, and between them they already covered every provider — native
// Anthropic and Ollama via BandByContext, Bedrock and Zen via Unpriced, since
// neither ever set a rate. The dollar branch was unreachable in practice.

// bedrockRoutes are LiteLLM's explicit Bedrock route prefixes ("bedrock/<route>/<id>").
var bedrockRoutes = []string{"converse/", "invoke/", "converse_like/", "agent/", "agentcore/", "async_invoke/", "openai/"}

// NormalizeBedrockUpstream prepends the "bedrock/" LiteLLM provider prefix if the
// user omitted it, so "us.anthropic.claude-..." and "bedrock/us.anthropic..."
// both work. A non-Anthropic id with no explicit route is pinned to
// "bedrock/converse/": LiteLLM sends Bedrock models it doesn't recognise to
// InvokeModel with a Hugging Face chat template, which crashes on Claude Code's
// message format. Anthropic ids and any route the user typed are left alone.
func NormalizeBedrockUpstream(upstream string) string {
	if upstream == "" {
		return upstream
	}
	rest := strings.TrimPrefix(upstream, "bedrock/")
	for _, r := range bedrockRoutes {
		if strings.HasPrefix(rest, r) {
			return "bedrock/" + rest
		}
	}
	if strings.Contains(rest, "anthropic.") {
		return "bedrock/" + rest
	}
	return "bedrock/converse/" + rest
}

// NormalizeOllamaUpstream prepends the "ollama_chat/" LiteLLM provider prefix if
// the user omitted it, so "glm-5.3" and "ollama_chat/glm-5.3" both work.
func NormalizeOllamaUpstream(upstream string) string {
	if upstream != "" && !strings.HasPrefix(upstream, OllamaUpstreamPrefix) {
		return OllamaUpstreamPrefix + upstream
	}
	return upstream
}

// OllamaCatalogID derives the catalog ID for an Ollama upstream: "ollama-" plus
// the model name, colons and dots preserved.
//
// The prefix exists because catalog IDs must be unique and Ollama and OpenCode
// Zen both serve models named glm-5.2. It is a hyphen rather than a slash
// because the ID is used both as ANTHROPIC_MODEL and as LiteLLM's model_name,
// where a slash parses as a provider prefix.
//
// This is the single source of truth: the Models drawer derives IDs by mangling
// dots and colons to hyphens, which would mint a second catalog row for a model
// added manually rather than discovered. AddModel calls this instead.
func OllamaCatalogID(upstream string) string {
	return "ollama-" + strings.TrimPrefix(upstream, OllamaUpstreamPrefix)
}

// Config is the resolved Commander configuration.
type Config struct {
	TmuxSession  string `toml:"tmux_session"`
	DefaultModel string `toml:"default_model"`
	// AnthropicCatalogRev is the anthropic.CatalogRev this config was last
	// merged against. Absent (0) on configs written before catalog merging
	// existed, which is what makes them pick it up on first launch.
	//
	// Declared before Models and Providers on purpose: the encoder emits fields
	// in declaration order, and a bare key written after an array of tables
	// belongs to that table in TOML, not to the document. Emitted last, this
	// would decode into a Model and be lost — leaving the revision at 0 so every
	// launch re-merged and rewrote the file, resurrecting deleted models.
	AnthropicCatalogRev int `toml:"anthropic_catalog_rev,omitempty"`
	// DefaultProfile is the profile used for folders without one. A bare key,
	// so it is declared before the arrays of tables (see above).
	DefaultProfile string `toml:"default_profile,omitempty"`
	// Local holds settings for Ollama on this machine.
	Local     LocalSettings `toml:"local,omitempty"`
	Models    []Model       `toml:"models"`
	Providers []Provider    `toml:"providers,omitempty"`
	// Profiles are the user's own capability profiles (built-ins are not stored).
	Profiles []Profile `toml:"profiles,omitempty"`
}

// isBedrockClaude reports a Claude model served by Bedrock.
func isBedrockClaude(m Model) bool {
	return m.Provider == ProviderBedrock && strings.Contains(m.Upstream, "anthropic.claude")
}

// SupportsVision reports whether the model reads image blocks itself: Claude
// on Bedrock, or any model that reports "vision" (Ollama's /api/show, or
// Bedrock's inputModalities, refreshed on Discover). Unknown is false, so the
// capability layer reads the image on this Mac instead: never guess.
func SupportsVision(m Model) bool {
	if isBedrockClaude(m) {
		return true
	}
	// A local model sees images only once qualification proved it reads one;
	// a "vision" capability alone has been seen to answer about images it
	// never received.
	if m.Provider == ProviderOllamaLocal {
		return m.HasLocalRole("helper")
	}
	for _, c := range m.Capabilities {
		if c == "vision" {
			return true
		}
	}
	return false
}

// SupportsPDF reports whether the model reads document (PDF) blocks itself.
// Only Claude does (baseline: Ergo and glm-5.3 saw nothing; Qwen3-VL invented
// the content).
func SupportsPDF(m Model) bool { return isBedrockClaude(m) }

// IsRouted reports whether this model must go through the local LiteLLM proxy.
func (m Model) IsRouted() bool { return m.Provider != ProviderAnthropic }

// AutoContinueOn is the effective auto-continue setting.
func (m Model) AutoContinueOn() bool {
	if m.AutoContinue != nil {
		return *m.AutoContinue
	}
	return m.IsRouted()
}

// Model returns the catalog model with the given ID.
func (c Config) Model(id string) (Model, bool) {
	for _, m := range c.Models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// Default is the first-run starter catalog: native Anthropic models only, so
// the app is launchable with zero keys on a claude.ai subscription. Built from
// the anthropic package's catalog rather than a second hand-written list, which
// is how the picker came to be two releases behind.
func Default() Config {
	return Config{
		TmuxSession:         "commander",
		DefaultModel:        anthropic.DefaultID,
		Models:              AnthropicModels(),
		AnthropicCatalogRev: anthropic.CatalogRev,
	}
}

// AnthropicModels is the built-in native catalog as catalog entries.
func AnthropicModels() []Model {
	cat := anthropic.Catalog()
	out := make([]Model, 0, len(cat))
	for _, m := range cat {
		out = append(out, Model{
			ID: m.ID, Label: m.Label, Provider: ProviderAnthropic,
			MaxInputTokens: m.MaxInputTokens, MaxOutputTokens: m.MaxOutputTokens,
		})
	}
	return out
}

// Load reads and validates a TOML config file.
func Load(path string) (Config, error) {
	var c Config
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return Config{}, fmt.Errorf("decode %s: %w", path, err)
	}
	if c.TmuxSession == "" {
		c.TmuxSession = "commander"
	}
	if len(c.Models) == 0 {
		return Config{}, fmt.Errorf("config %s: at least one [[models]] entry required", path)
	}
	if c.DefaultModel != "" {
		if _, ok := c.Model(c.DefaultModel); !ok {
			return Config{}, fmt.Errorf("config %s: default_model %q not found in catalog", path, c.DefaultModel)
		}
	}
	seenProv := map[string]bool{}
	for _, p := range c.Providers {
		if !slices.Contains(DefinableProviderTypes, p.Type) {
			return Config{}, fmt.Errorf("config %s: unknown provider type %q", path, p.Type)
		}
		if seenProv[p.Type] {
			return Config{}, fmt.Errorf("config %s: duplicate provider type %q", path, p.Type)
		}
		seenProv[p.Type] = true
	}
	c.MigrateProviders()
	return c, nil
}

// Save writes the catalog to path as TOML (atomic temp+rename). Commander owns
// this file's contents — comments/formatting are not preserved.
// stripLocal drops what is never stored for ollama-local: the base (resolved
// from the runtime each time) and any key ref.
func stripLocal(c Config) Config {
	models := make([]Model, len(c.Models))
	for i, m := range c.Models {
		if m.Provider == ProviderOllamaLocal {
			m.APIBase, m.KeyEnv = "", ""
		}
		models[i] = m
	}
	c.Models = models
	provs := make([]Provider, len(c.Providers))
	for i, p := range c.Providers {
		if p.Type == ProviderOllamaLocal {
			p.APIBase = ""
		}
		provs[i] = p
	}
	c.Providers = provs
	return c
}

func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := toml.NewEncoder(tmp).Encode(stripLocal(c)); err != nil {
		tmp.Close()
		return fmt.Errorf("encode config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
