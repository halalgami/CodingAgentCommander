package router

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

func TestGenerateConfigRoutedOnly(t *testing.T) {
	models := []config.Model{
		{ID: "claude-opus-4-8", Provider: "anthropic"}, // native, excluded
		{ID: "gpt-5.5", Provider: "zen", Upstream: "openai/gpt-5.5", APIBase: "https://opencode.ai/zen/v1", KeyEnv: "ZEN_KEY"},
	}
	out, err := GenerateConfig(models, "sk-master", Options{})
	if err != nil {
		t.Fatalf("GenerateConfig: %v", err)
	}
	var parsed struct {
		ModelList []struct {
			ModelName     string `yaml:"model_name"`
			LitellmParams struct {
				Model   string `yaml:"model"`
				APIBase string `yaml:"api_base"`
				APIKey  string `yaml:"api_key"`
			} `yaml:"litellm_params"`
		} `yaml:"model_list"`
		GeneralSettings struct {
			MasterKey string `yaml:"master_key"`
		} `yaml:"general_settings"`
		LitellmSettings struct {
			DropParams   bool   `yaml:"drop_params"`
			ModifyParams bool   `yaml:"modify_params"`
			Callbacks    string `yaml:"callbacks"`
		} `yaml:"litellm_settings"`
	}
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !parsed.LitellmSettings.DropParams {
		t.Error("drop_params should be true")
	}
	if !parsed.LitellmSettings.ModifyParams {
		t.Error("modify_params should be true (Bedrock Converse rejects tool history without a tool list)")
	}
	if parsed.LitellmSettings.Callbacks != HookModule+".proxy_handler_instance" {
		t.Errorf("callbacks = %q, want the strip_thinking hook", parsed.LitellmSettings.Callbacks)
	}
	if len(parsed.ModelList) != 1 {
		t.Fatalf("expected 1 routed model, got %d", len(parsed.ModelList))
	}
	e := parsed.ModelList[0]
	// openai/* upstreams are rewritten to hosted_vllm/* so the anthropic->openai
	// bridge uses /chat/completions (not the Responses API the gateway lacks).
	if e.ModelName != "gpt-5.5" || e.LitellmParams.Model != "hosted_vllm/gpt-5.5" ||
		e.LitellmParams.APIBase != "https://opencode.ai/zen/v1" ||
		e.LitellmParams.APIKey != "os.environ/ZEN_KEY" {
		t.Errorf("entry wrong: %+v", e)
	}
	if parsed.GeneralSettings.MasterKey != "sk-master" {
		t.Errorf("master key = %q", parsed.GeneralSettings.MasterKey)
	}
}

func TestGenerateConfigBedrock(t *testing.T) {
	models := []config.Model{
		{ID: "claude-opus-4-8", Provider: "anthropic"}, // native, excluded
		{ID: "bedrock-sonnet", Provider: "bedrock",
			Upstream: "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0", Region: "us-east-1"},
	}
	out, err := GenerateConfig(models, "sk-master", Options{})
	if err != nil {
		t.Fatalf("GenerateConfig: %v", err)
	}
	var parsed struct {
		ModelList []struct {
			ModelName     string `yaml:"model_name"`
			LitellmParams struct {
				Model              string `yaml:"model"`
				APIKey             string `yaml:"api_key"`
				APIBase            string `yaml:"api_base"`
				AWSAccessKeyID     string `yaml:"aws_access_key_id"`
				AWSSecretAccessKey string `yaml:"aws_secret_access_key"`
				AWSRegionName      string `yaml:"aws_region_name"`
			} `yaml:"litellm_params"`
		} `yaml:"model_list"`
	}
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(parsed.ModelList) != 1 {
		t.Fatalf("expected 1 routed model, got %d", len(parsed.ModelList))
	}
	e := parsed.ModelList[0]
	if e.ModelName != "bedrock-sonnet" ||
		e.LitellmParams.Model != "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0" ||
		e.LitellmParams.AWSAccessKeyID != "os.environ/"+config.AWSAccessKeyEnv ||
		e.LitellmParams.AWSSecretAccessKey != "os.environ/"+config.AWSSecretKeyEnv ||
		e.LitellmParams.AWSRegionName != "us-east-1" {
		t.Errorf("bedrock entry wrong: %+v", e)
	}
	// Bedrock must NOT carry a bearer api_key or api_base.
	if e.LitellmParams.APIKey != "" || e.LitellmParams.APIBase != "" {
		t.Errorf("bedrock entry should have no api_key/api_base: %+v", e)
	}
}

func TestGenerateConfigBedrockSessionToken(t *testing.T) {
	models := []config.Model{
		{ID: "bedrock-sonnet", Provider: "bedrock",
			Upstream: "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0", Region: "us-east-1"},
	}
	// Without the option, no session token line.
	off, _ := GenerateConfig(models, "k", Options{})
	if strings.Contains(string(off), "aws_session_token") {
		t.Error("session token must be absent unless enabled (empty token breaks SigV4)")
	}
	// With it, the env ref is wired.
	on, _ := GenerateConfig(models, "k", Options{AWSSessionToken: true})
	if !strings.Contains(string(on), "aws_session_token: os.environ/"+config.AWSSessionTokenEnv) {
		t.Errorf("session token ref missing: %s", on)
	}
}

func TestThinkingSkipIDs(t *testing.T) {
	models := []config.Model{
		{ID: "bedrock-claude", Provider: "bedrock", Upstream: "bedrock/us.anthropic.claude-sonnet-4-20250514-v1:0"},
		{ID: "bedrock-nova", Provider: "bedrock", Upstream: "bedrock/us.amazon.nova-pro-v1:0"},
		{ID: "kimi", Provider: "zen", Upstream: "openai/kimi", KeyEnv: "ZEN_KEY"},
		{ID: "opus", Provider: "anthropic"},
	}
	got := ThinkingSkipIDs(models)
	if len(got) != 1 || got[0] != "bedrock-claude" {
		t.Errorf("ThinkingSkipIDs = %v, want [bedrock-claude] (only anthropic-on-bedrock)", got)
	}
}

func TestToolModelIDs(t *testing.T) {
	models := []config.Model{
		// Converse-routed Bedrock models: base ids, geo/global prefix stripped.
		{ID: "ergo-us", Provider: "bedrock", Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
		{ID: "ergo-global", Provider: "bedrock", Upstream: "bedrock/converse/global.amazon.ergo-1.0"},
		{ID: "nova", Provider: "bedrock", Upstream: "bedrock/converse/amazon.nova-pro-v1:0"},
		// Not converse-routed: LiteLLM's own tool gate already handles these.
		{ID: "claude", Provider: "bedrock", Upstream: "bedrock/us.anthropic.claude-opus-5-5"},
		{ID: "kimi", Provider: "zen", Upstream: "openai/kimi", KeyEnv: "ZEN_KEY"},
		{ID: "opus", Provider: "anthropic"},
	}
	got := ToolModelIDs(models)
	want := []string{"amazon.ergo-1.0", "amazon.nova-pro-v1:0"} // deduplicated, sorted
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("ToolModelIDs = %v, want %v", got, want)
	}
}

func TestHookRegistersToolModels(t *testing.T) {
	src := string(HookSource())
	if !strings.Contains(src, ToolModelsEnv) {
		t.Errorf("hook must read %s env", ToolModelsEnv)
	}
	if !strings.Contains(src, "supports_function_calling") {
		t.Error("hook must register tool support for the listed models")
	}
}

// TestHookKeepsToolsForErgo runs the generated hook inside Commander's own
// LiteLLM venv and checks the regression end to end: without the hook, LiteLLM
// drops `tools` for amazon.ergo-1.0 (drop_params), so the model never sees
// Claude Code's tools. Skipped where the venv isn't installed.
func TestHookKeepsToolsForErgo(t *testing.T) {
	home, _ := os.UserHomeDir()
	py := filepath.Join(home, "Library", "Application Support", "Commander", "runtime", "venv", "bin", "python")
	if _, err := os.Stat(py); err != nil {
		t.Skip("Commander LiteLLM venv not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, HookFile), HookSource(), 0o644); err != nil {
		t.Fatal(err)
	}
	probe := `import sys, litellm
from litellm.utils import get_optional_params
litellm.drop_params = True
tools = [{"type": "function", "function": {"name": "Read", "parameters": {"type": "object", "properties": {}}}}]
def kept():
    p = get_optional_params(model="converse/us.amazon.ergo-1.0", custom_llm_provider="bedrock", tools=tools, max_tokens=100)
    return "tools" in p or "toolConfig" in p
before = kept()
sys.path.insert(0, sys.argv[1])
import strip_thinking  # registers at import, as the proxy's callback import does
print(before, kept())
`
	cmd := exec.Command(py, "-c", probe, dir)
	cmd.Env = append(os.Environ(), ToolModelsEnv+"=amazon.ergo-1.0", "LITELLM_LOCAL_MODEL_COST_MAP=True")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("probe failed: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if got := lines[len(lines)-1]; got != "False True" {
		t.Errorf("tools kept (before hook, after hook) = %q, want \"False True\"\n%s", got, out)
	}
}

func TestHookHonorsSkipEnv(t *testing.T) {
	src := string(HookSource())
	if !strings.Contains(src, SkipThinkingEnv) {
		t.Errorf("hook must read %s env", SkipThinkingEnv)
	}
	if !strings.Contains(src, `data.get("model") in _SKIP`) {
		t.Error("hook must short-circuit skipped model_names before stripping")
	}
}

func TestLitellmModelMapping(t *testing.T) {
	if got := litellmModel("openai/glm-5.2"); got != "hosted_vllm/glm-5.2" {
		t.Errorf("openai/ not rewritten: %q", got)
	}
	if got := litellmModel("anthropic/qwen3.6-plus"); got != "anthropic/qwen3.6-plus" {
		t.Errorf("anthropic/ must pass through: %q", got)
	}
}

func TestHookSource(t *testing.T) {
	src := string(HookSource())
	for _, want := range []string{"proxy_handler_instance", "async_pre_call_hook", "thinking", "reasoning_effort"} {
		if !strings.Contains(src, want) {
			t.Errorf("hook source missing %q", want)
		}
	}
	if HookFile != "strip_thinking.py" {
		t.Errorf("HookFile = %q", HookFile)
	}
}

func TestGenerateConfigOllama(t *testing.T) {
	models := []config.Model{
		{
			ID: "ollama-glm-5.3", Provider: config.ProviderOllama,
			Upstream: "ollama_chat/glm-5.3",
			APIBase:  config.OllamaDefaultAPIBase, KeyEnv: config.OllamaKeyEnv,
		},
	}
	out, err := GenerateConfig(models, "sk-master", Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)

	// The upstream must survive verbatim: litellmModel rewrites "openai/" to
	// "hosted_vllm/", and an Ollama entry caught by that rule would 404.
	if !strings.Contains(got, "model: ollama_chat/glm-5.3") {
		t.Errorf("upstream rewritten or missing:\n%s", got)
	}
	if !strings.Contains(got, "api_base: https://ollama.com") {
		t.Errorf("api_base missing or suffixed:\n%s", got)
	}
	// Keys are referenced, never inlined -- and under a name LiteLLM never
	// reads on its own (ProxyEnvName).
	if !strings.Contains(got, "api_key: os.environ/COMMANDER_OLLAMA_CLOUD_KEY") {
		t.Errorf("api_key must be an os.environ ref:\n%s", got)
	}
	// Without this, Ollama thinks by default on every turn: the strip hook pops
	// reasoning_effort, which is the only thing that would otherwise set `think`.
	if !strings.Contains(got, "think: false") {
		t.Errorf("think: false missing -- thinking silently defaults ON:\n%s", got)
	}
}

func TestGenerateConfigThinkOnlyForOllama(t *testing.T) {
	models := []config.Model{
		{ID: "glm", Provider: config.ProviderOpencodeGo, Upstream: "openai/glm-5.2",
			APIBase: config.ZenDefaultAPIBase, KeyEnv: config.ZenKeyEnv},
		{ID: "br", Provider: config.ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-sonnet-5", Region: "us-east-1"},
	}
	out, err := GenerateConfig(models, "sk-master", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "think:") {
		t.Errorf("think must not appear for non-ollama providers:\n%s", out)
	}
}

func TestModelInfoEnv(t *testing.T) {
	t.Setenv(OllamaAPIBaseEnv, "")
	ollama := config.Model{ID: "ollama-kimi-k3", Provider: config.ProviderOllama, Upstream: "ollama_chat/kimi-k3", APIBase: "https://ollama.com", KeyEnv: config.OllamaKeyEnv}
	zen := config.Model{ID: "gpt-5.5", Provider: "zen", Upstream: "openai/gpt-5.5", APIBase: "https://opencode.ai/zen/v1", KeyEnv: "ZEN_KEY"}
	native := config.Model{ID: "claude-opus-5", Provider: config.ProviderAnthropic}

	got := ModelInfoEnv([]config.Model{native, zen, ollama})
	if len(got) != 1 || got[0] != "OLLAMA_API_BASE=https://ollama.com" {
		t.Fatalf("ModelInfoEnv = %q, want [OLLAMA_API_BASE=https://ollama.com]", got)
	}
	// Without an ollama-cloud model LiteLLM never takes the lookup path, and
	// setting the var anyway would only leak into an unrelated environment.
	if got := ModelInfoEnv([]config.Model{native, zen}); got != nil {
		t.Fatalf("ModelInfoEnv without ollama = %q, want nil", got)
	}
	unresolved := ollama
	unresolved.APIBase = ""
	if got := ModelInfoEnv([]config.Model{unresolved}); got != nil {
		t.Fatalf("ModelInfoEnv with blank api_base = %q, want nil", got)
	}
	// The upstream prefix decides, not the provider.
	lan := config.Model{ID: "llama3", Provider: config.ProviderOpencodeGo, Upstream: "ollama_chat/llama3", APIBase: "http://10.0.0.5:11434"}
	if got := ModelInfoEnv([]config.Model{zen, lan}); len(got) != 1 || got[0] != "OLLAMA_API_BASE=http://10.0.0.5:11434" {
		t.Fatalf("ModelInfoEnv for an ollama_chat upstream under another provider = %q", got)
	}
	// A value the user already set wins over ours.
	t.Setenv(OllamaAPIBaseEnv, "http://127.0.0.1:11434")
	if got := ModelInfoEnv([]config.Model{ollama}); got != nil {
		t.Fatalf("ModelInfoEnv overrode a user-set OLLAMA_API_BASE: %q", got)
	}
}

// TestHookPython runs hook_test.py against the generated hook inside
// Commander's LiteLLM venv. Skipped where the venv isn't installed.
func TestHookPython(t *testing.T) {
	home, _ := os.UserHomeDir()
	py := filepath.Join(home, "Library", "Application Support", "Commander", "runtime", "venv", "bin", "python")
	if _, err := os.Stat(py); err != nil {
		t.Skip("Commander LiteLLM venv not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, HookFile), HookSource(), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, "hook_test.py", dir)
	cmd.Env = append(os.Environ(),
		"LITELLM_LOCAL_MODEL_COST_MAP=True",
		SkipThinkingEnv+"=bedrock-claude",
		EffortMapEnv+`={"ergo":{"style":"reasoning-object","levels":{"low":"low","medium":"medium","high":"high","xhigh":"xhigh","max":"max","default":"medium"},"min_output":8192},"ollama-glm":{"style":"ollama-think","levels":{"low":"low","medium":"low","high":"high","xhigh":"high","max":"max","default":"low"},"off":"low","hasOff":true},"gptoss":{"style":"reasoning-effort","levels":{"low":"low","medium":"medium","high":"high","xhigh":"high","max":"high","default":"medium"}}}`,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hook_test.py failed: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}

func TestHookPatchesOllama(t *testing.T) {
	src := string(HookSource())
	for _, want := range []string{"OllamaChatConfig", "tool_name", "_snapshot_tool_calls", "_restore"} {
		if !strings.Contains(src, want) {
			t.Errorf("hook source missing %q", want)
		}
	}
}

func TestGenerateConfigWebsearchEntry(t *testing.T) {
	models := []config.Model{{ID: "ollama-glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3", KeyEnv: config.OllamaKeyEnv, APIBase: "https://ollama.com"}}
	out, err := GenerateConfig(models, "mk", Options{CapabilityURL: "http://127.0.0.1:4321", CapabilityToken: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"model_name: commander-websearch", "model: anthropic/commander-websearch", "api_base: http://127.0.0.1:4321/capability/anthropic", "api_key: tok"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
}

func TestGenerateConfigNoCapabilityNoEntry(t *testing.T) {
	out, _ := GenerateConfig(nil, "mk", Options{})
	if strings.Contains(string(out), "commander-websearch") {
		t.Errorf("%s", out)
	}
}

func TestNativeMediaEnv(t *testing.T) {
	got := NativeMedia([]config.Model{
		{ID: "bc", Provider: config.ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-opus-5-5"},
		{ID: "kimi", Provider: config.ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"vision"}},
		{ID: "glm", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3"},
		{ID: "opus", Provider: config.ProviderAnthropic},
	})
	if strings.Join(got["bc"], ",") != "image,document" || strings.Join(got["kimi"], ",") != "image" {
		t.Errorf("%v", got)
	}
	if _, ok := got["glm"]; ok {
		t.Errorf("glm reads nothing natively: %v", got)
	}
	if _, ok := got["opus"]; ok {
		t.Errorf("native models aren't routed: %v", got)
	}
}
