package launch

import (
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

func TestEnvNativeAnthropic(t *testing.T) {
	env, err := Env(config.Model{ID: "claude-opus-4-8", Provider: "anthropic"})
	if err != nil {
		t.Fatalf("Env: %v", err)
	}
	if env["ANTHROPIC_MODEL"] != "claude-opus-4-8" {
		t.Errorf("ANTHROPIC_MODEL = %q", env["ANTHROPIC_MODEL"])
	}
	if _, ok := env["ANTHROPIC_BASE_URL"]; ok {
		t.Error("native mode must not set ANTHROPIC_BASE_URL")
	}
}

func TestEnvRejectsNonAnthropicInM1(t *testing.T) {
	if _, err := Env(config.Model{ID: "gpt-5.5", Provider: "zen"}); err == nil {
		t.Fatal("expected error for non-anthropic provider in M1")
	}
}

func TestCommand(t *testing.T) {
	if got := Command(); len(got) != 1 || got[0] != "claude" {
		t.Errorf("Command() = %v, want [claude]", got)
	}
}

func TestRoutedEnv(t *testing.T) {
	env, err := RoutedEnv(config.Model{ID: "gpt-5.5", Provider: "zen"}, 4000, "sk-master")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	if env["ANTHROPIC_BASE_URL"] != "http://localhost:4000" {
		t.Errorf("base url = %q", env["ANTHROPIC_BASE_URL"])
	}
	if env["ANTHROPIC_AUTH_TOKEN"] != "sk-master" {
		t.Errorf("auth token = %q", env["ANTHROPIC_AUTH_TOKEN"])
	}
	if env["ANTHROPIC_MODEL"] != "gpt-5.5" {
		t.Errorf("model = %q", env["ANTHROPIC_MODEL"])
	}
}

func TestRoutedEnvRejectsNative(t *testing.T) {
	if _, err := RoutedEnv(config.Model{ID: "claude-opus-4-8", Provider: "anthropic"}, 4000, "k"); err == nil {
		t.Fatal("expected error routing a native anthropic model")
	}
}

// EnvKeys drives the clearing done on every launch, so anything Env or
// RoutedEnv can set must appear in it. A variable that drifts out of the list
// stops being cleared, and a routed session's copy of it survives into the next
// native one — the failure that made Anthropic sessions answer as GLM.
func TestEnvKeysCoversEverythingSet(t *testing.T) {
	keys := map[string]bool{}
	for _, k := range EnvKeys() {
		keys[k] = true
	}
	native, err := Env(config.Model{ID: "claude-opus-4-8", Provider: "anthropic"})
	if err != nil {
		t.Fatalf("Env: %v", err)
	}
	routed, err := RoutedEnv(config.Model{ID: "gpt-5.5", Provider: "zen"}, 4000, "sk-master")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	// A labelled model sets the most keys (helper models, display names).
	labelled, err := RoutedEnv(ergoModel, 4000, "sk-master")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	for _, env := range []map[string]string{native, routed, labelled} {
		for k := range env {
			if !keys[k] {
				t.Errorf("%s is set on launch but missing from EnvKeys(), so it is never cleared", k)
			}
		}
	}
}

// A rejected key cost a measured 244s and an upstream 500 a measured 249s
// before surfacing, because Claude Code — not LiteLLM — retries with an
// unbounded backoff ladder (9+ requests over 111s and still climbing against a
// constant 500). Bounding it turns a four-minute silent stall into a few
// seconds. Routed sessions only: native Anthropic benefits from retrying a
// genuine overload, and it is not the path that stalls.
func TestRoutedEnvBoundsTheRetryLadder(t *testing.T) {
	routed, err := RoutedEnv(config.Model{ID: "gpt-5.5", Provider: "zen"}, 4000, "sk-master")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	if got := routed[EnvMaxRetries]; got != RoutedMaxRetries {
		t.Errorf("%s = %q, want %q: an unbounded ladder is a 4-minute stall", EnvMaxRetries, got, RoutedMaxRetries)
	}
	// Not zero: a routed interactive session should survive one transient
	// upstream blip rather than failing the user's turn on it. Workers use 0
	// (internal/delegate) because a delegated task should fail fast and report.
	if RoutedMaxRetries == "0" {
		t.Error("0 would fail an interactive turn on any transient blip; delegate workers use 0, sessions should not")
	}

	native, err := Env(config.Model{ID: "claude-opus-4-8", Provider: "anthropic"})
	if err != nil {
		t.Fatalf("Env: %v", err)
	}
	if _, ok := native[EnvMaxRetries]; ok {
		t.Errorf("native must not bound retries: an Anthropic overload is worth retrying")
	}
}

var ergoModel = config.Model{
	ID: "bedrock-us-amazon-ergo-1-0", Label: "Bedrock · Amazon Ergo 1.0 · US",
	Provider: "bedrock", Upstream: "bedrock/converse/us.amazon.ergo-1.0",
}

// Claude Code asks for its opus/sonnet/haiku/fable aliases and a subagent
// model for background work, Explore and subagents. Behind the proxy those
// names don't exist (a routed session logged a 400 for "claude-sonnet-5"), so
// every role points at the session's own model.
func TestRoutedEnvServesHelperModels(t *testing.T) {
	env, err := RoutedEnv(ergoModel, 4000, "sk-master")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	for _, k := range []string{
		"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL",
		"CLAUDE_CODE_SUBAGENT_MODEL",
	} {
		if env[k] != ergoModel.ID {
			t.Errorf("%s = %q, want %q", k, env[k], ergoModel.ID)
		}
	}
	if env["CLAUDE_CODE_SUBAGENT_MODEL_FORCE"] != "1" {
		t.Errorf("CLAUDE_CODE_SUBAGENT_MODEL_FORCE = %q, want 1", env["CLAUDE_CODE_SUBAGENT_MODEL_FORCE"])
	}
	for _, tier := range []string{"OPUS", "SONNET", "HAIKU", "FABLE"} {
		if got := env["ANTHROPIC_DEFAULT_"+tier+"_MODEL_NAME"]; got != ergoModel.Label {
			t.Errorf("%s name = %q, want the label", tier, got)
		}
		if got := env["ANTHROPIC_DEFAULT_"+tier+"_MODEL_DESCRIPTION"]; got != "Routed by Commander (bedrock)" {
			t.Errorf("%s description = %q", tier, got)
		}
	}
}

func TestRoutedEnvOmitsEmptyLabel(t *testing.T) {
	m := ergoModel
	m.Label = ""
	env, err := RoutedEnv(m, 4000, "k")
	if err != nil {
		t.Fatalf("RoutedEnv: %v", err)
	}
	for k := range env {
		if len(k) > 5 && k[len(k)-5:] == "_NAME" {
			t.Errorf("%s set with an empty label; Claude Code would show a blank name", k)
		}
	}
}

func TestEnvUnchangedForNative(t *testing.T) {
	env, err := Env(config.Model{ID: "claude-opus-5-5", Provider: "anthropic"})
	if err != nil {
		t.Fatalf("Env: %v", err)
	}
	if len(env) != 1 || env["ANTHROPIC_MODEL"] != "claude-opus-5-5" {
		t.Errorf("native env = %v, want exactly ANTHROPIC_MODEL", env)
	}
}

// Without a window Claude Code assumes 1M for an unknown id, so a 128k model
// would overflow before compaction; the session always gets Commander's window.
func TestRoutedEnvContextTokens(t *testing.T) {
	env, _ := RoutedEnv(ergoModel, 4000, "k")
	if got := env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"]; got != "1048576" {
		t.Errorf("Ergo window = %q, want 1048576", got)
	}
	ollama := config.Model{ID: "ollama-x", Provider: "ollama-cloud", Upstream: "ollama_chat/x"}
	env, _ = RoutedEnv(ollama, 4000, "k")
	if got := env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"]; got != "128000" {
		t.Errorf("unknown-limit window = %q, want the 128000 default", got)
	}
}

func TestRoutedEnvLocal(t *testing.T) {
	m := config.Model{ID: "local-q", Provider: config.ProviderOllamaLocal, Upstream: "ollama_chat/q", NumCtx: 65536, MaxInputTokens: 262144}
	env, err := RoutedEnv(m, 4000, "k")
	if err != nil {
		t.Fatal(err)
	}
	if env[EnvMaxContext] != "65536" || env[EnvMaxOutput] != "8192" {
		t.Fatalf("ctx=%q out=%q", env[EnvMaxContext], env[EnvMaxOutput])
	}
	cloud := config.Model{ID: "ollama-q", Provider: config.ProviderOllama, Upstream: "ollama_chat/q"}
	if env, _ := RoutedEnv(cloud, 4000, "k"); env[EnvMaxOutput] != "" {
		t.Fatalf("cloud got max output %q", env[EnvMaxOutput])
	}
}
