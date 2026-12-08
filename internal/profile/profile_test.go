package profile

import (
	"strings"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

var catalog = []config.Model{
	{ID: "bedrock-us-amazon-ergo-1-0", Label: "Bedrock · Ergo", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
	{ID: "bedrock-qwen-qwen3-vl-235b-a22b", Label: "Bedrock · Qwen3-VL", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b"},
	{ID: "ollama-glm-5.3", Label: "Ollama · glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3", Capabilities: []string{"completion", "tools", "thinking"}},
	{ID: "ollama-kimi-k3", Label: "Ollama · kimi-k3", Provider: config.ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"completion", "tools", "vision"}},
	{ID: "ollama-old-vision", Label: "Ollama · old", Provider: config.ProviderOllama, Upstream: "ollama_chat/old", Capabilities: []string{"vision"}, Retired: true},
}

func byID(id string) config.Model {
	for _, m := range catalog {
		if m.ID == id {
			return m
		}
	}
	panic(id)
}

func builtin(id string) config.Profile {
	for _, p := range BuiltIns() {
		if p.ID == id {
			return p
		}
	}
	panic(id)
}

func TestBuiltInsGuardOn(t *testing.T) {
	got := BuiltIns()
	if len(got) != 3 {
		t.Fatalf("want 3 built-ins, got %d", len(got))
	}
	for _, p := range got {
		if !p.AWSGuard || p.Reasoning != config.ReasoningOff || p.ImageText != config.WhereMac || p.PDF != config.WhereMac || !p.HelperOnlyLowText {
			t.Errorf("%s: %+v", p.ID, p)
		}
	}
	if builtin("ollama-first").Search != config.SearchOllama || builtin("aws-only").Search != config.SearchAgentCore || builtin("private").Search != config.SearchOff {
		t.Error("built-in search backends wrong")
	}
}

func TestResolveUnknownFallsBackToDefault(t *testing.T) {
	cfg := config.Config{DefaultProfile: "aws-only"}
	if got := Resolve(cfg, "nope"); got.ID != "aws-only" {
		t.Errorf("unknown id: got %q", got.ID)
	}
	if got := Resolve(cfg, ""); got.ID != "aws-only" {
		t.Errorf("empty id: got %q", got.ID)
	}
	if got := Resolve(config.Config{DefaultProfile: "gone"}, ""); got.ID != "ollama-first" {
		t.Errorf("unknown default: got %q", got.ID)
	}
	user := config.Profile{ID: "mine", Name: "Mine"}
	if got := Resolve(config.Config{Profiles: []config.Profile{user}}, "mine"); got.Name != "Mine" {
		t.Errorf("user profile: got %+v", got)
	}
}

func TestEffectiveGuardBlocksOllamaForBedrock(t *testing.T) {
	e := Effect(builtin("ollama-first"), byID("bedrock-us-amazon-ergo-1-0"), catalog)
	if e.Helper != nil || e.HelperBlocked != BlockedGuard {
		t.Errorf("helper: %v %q", e.Helper, e.HelperBlocked)
	}
	if e.Search != config.SearchOff || e.SearchBlocked != BlockedGuard {
		t.Errorf("search: %q %q", e.Search, e.SearchBlocked)
	}
}

func TestEffectiveGuardOffAllows(t *testing.T) {
	p := builtin("ollama-first")
	p.AWSGuard = false
	e := Effect(p, byID("bedrock-us-amazon-ergo-1-0"), catalog)
	if e.Helper == nil || e.Helper.ID != "ollama-kimi-k3" || e.Search != config.SearchOllama {
		t.Errorf("guard off: %+v", e)
	}
}

func TestEffectiveOllamaSessionGetsHelper(t *testing.T) {
	e := Effect(builtin("ollama-first"), byID("ollama-glm-5.3"), catalog)
	if e.Helper == nil || e.Helper.ID != "ollama-kimi-k3" || e.HelperBlocked != "" || e.Search != config.SearchOllama {
		t.Errorf("%+v", e)
	}
}

func TestEffectiveOverrideWins(t *testing.T) {
	p := builtin("ollama-first")
	off := config.SearchOff
	follow := config.ReasoningFollow
	p.Overrides = []config.Override{{Model: "ollama-glm-5.3", Search: &off, Reasoning: &follow}}
	e := Effect(p, byID("ollama-glm-5.3"), catalog)
	if e.Search != config.SearchOff || e.SearchBlocked != BlockedOff || e.Reasoning != config.ReasoningFollow {
		t.Errorf("override: %+v", e)
	}
	if e2 := Effect(p, byID("ollama-kimi-k3"), catalog); e2.Search != config.SearchOllama {
		t.Errorf("override leaked to another model: %+v", e2)
	}
}

func TestResolveHelperSkipsRetired(t *testing.T) {
	cat := []config.Model{byID("ollama-old-vision")}
	if _, ok := ResolveHelper(config.Helper{Provider: config.ProviderOllama}, cat); ok {
		t.Error("retired model picked")
	}
	if _, ok := ResolveHelper(config.Helper{Provider: config.ProviderOllama, Model: "ollama-old-vision"}, cat); ok {
		t.Error("retired model picked by id")
	}
	m, ok := ResolveHelper(config.Helper{Provider: config.ProviderBedrock}, catalog)
	if !ok || m.ID != "bedrock-qwen-qwen3-vl-235b-a22b" {
		t.Errorf("bedrock helper: %v %v", m.ID, ok)
	}
}

func TestPrivateHelperNeedsSetup(t *testing.T) {
	e := Effect(builtin("private"), byID("ollama-glm-5.3"), catalog)
	if e.Helper != nil || e.HelperBlocked != BlockedSetup {
		t.Errorf("%+v", e)
	}
}

func TestSummaryAWSOnlyMentionsAgentCoreCost(t *testing.T) {
	lines := Summary(Effect(builtin("aws-only"), byID("bedrock-us-amazon-ergo-1-0"), catalog))
	if !strings.Contains(strings.Join(lines, "\n"), "$7 per 1,000") {
		t.Errorf("%q", lines)
	}
}

func TestSummaryGuardOffWarns(t *testing.T) {
	p := builtin("ollama-first")
	p.AWSGuard = false
	lines := Summary(Effect(p, byID("ollama-glm-5.3"), catalog))
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "AWS guard is off:") {
		t.Errorf("%q", lines)
	}
}

func TestSummaryGuardBlockedSaysSo(t *testing.T) {
	lines := strings.Join(Summary(Effect(builtin("ollama-first"), byID("bedrock-us-amazon-ergo-1-0"), catalog)), "\n")
	if !strings.Contains(lines, "blocked by the AWS guard") {
		t.Errorf("%q", lines)
	}
}

func TestMismatchAWSProfileOllamaModel(t *testing.T) {
	got := Mismatch(Effect(builtin("aws-only"), byID("ollama-glm-5.3"), catalog))
	if got != "This profile keeps work in AWS, but Ollama · glm-5.3 runs on Ollama Cloud." {
		t.Errorf("%q", got)
	}
	if got := Mismatch(Effect(builtin("aws-only"), byID("bedrock-us-amazon-ergo-1-0"), catalog)); got != "" {
		t.Errorf("bedrock model: %q", got)
	}
	if got := Mismatch(Effect(builtin("ollama-first"), byID("ollama-glm-5.3"), catalog)); got != "" {
		t.Errorf("ollama profile: %q", got)
	}
}
