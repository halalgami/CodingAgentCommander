package bedrock

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
)

func TestBaseModelID(t *testing.T) {
	cases := map[string]string{
		"us.anthropic.claude-sonnet-4-20250514-v1:0":   "anthropic.claude-sonnet-4-20250514-v1:0",
		"eu.anthropic.claude-3-7-sonnet-20250219-v1:0": "anthropic.claude-3-7-sonnet-20250219-v1:0",
		"apac.amazon.nova-pro-v1:0":                    "amazon.nova-pro-v1:0",
		"us-gov.anthropic.claude-v2":                   "anthropic.claude-v2",
		"anthropic.claude-v2":                          "anthropic.claude-v2", // no geo prefix
		"global.amazon.ergo-1.0":                       "amazon.ergo-1.0",
	}
	for in, want := range cases {
		if got := baseModelID(in); got != want {
			t.Errorf("baseModelID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlug(t *testing.T) {
	if got := slug("us.anthropic.claude-sonnet-4-20250514-v1:0"); got != "bedrock-us-anthropic-claude-sonnet-4-20250514-v1-0" {
		t.Errorf("slug = %q", got)
	}
}

func TestOnDemandAndAnthropic(t *testing.T) {
	claude := types.FoundationModelSummary{
		ModelId:                 aws.String("anthropic.claude-v2"),
		ProviderName:            aws.String("Anthropic"),
		InferenceTypesSupported: []types.InferenceType{types.InferenceTypeOnDemand},
	}
	if !onDemand(claude) || !isAnthropic(claude) {
		t.Error("claude should be on-demand and anthropic")
	}
	provisioned := types.FoundationModelSummary{
		ModelId:                 aws.String("amazon.titan"),
		ProviderName:            aws.String("Amazon"),
		InferenceTypesSupported: []types.InferenceType{types.InferenceTypeProvisioned},
	}
	if onDemand(provisioned) {
		t.Error("provisioned-only model must not report on-demand")
	}
	if isAnthropic(provisioned) {
		t.Error("amazon model is not anthropic")
	}
}

func TestListModelsRequiresCreds(t *testing.T) {
	// No network call should happen without creds.
	if _, err := ListModels(context.Background(), "", "", "", "us-east-1", ScopeGeo); err == nil {
		t.Error("expected error when access key/secret are empty")
	}
}

func TestAgentCapable(t *testing.T) {
	yes := []string{
		"anthropic.claude-opus-4-8-v1:0",
		"amazon.nova-pro-v1:0",
		"meta.llama3-3-70b-instruct-v1:0",
		"mistral.mistral-large-2402-v1:0",
		"cohere.command-r-plus-v1:0",
		"qwen.qwen3-coder-480b-v1:0",
		"openai.gpt-oss-120b-1:0",
		"amazon.ergo-1.0", // tool round trip verified on Converse 2026-12-03
	}
	no := []string{
		"amazon.titan-text-express-v1",
		"deepseek.r1-v1:0",
		"meta.llama3-70b-instruct-v1:0", // 3.0 — no converse tool use
		"mistral.mixtral-8x7b-instruct-v0:1",
	}
	for _, id := range yes {
		if !agentCapable(id) {
			t.Errorf("agentCapable(%q) = false, want true", id)
		}
	}
	for _, id := range no {
		if agentCapable(id) {
			t.Errorf("agentCapable(%q) = true, want false", id)
		}
	}
}

func TestPickProfiles(t *testing.T) {
	ids := []string{
		"us.amazon.ergo-1.0", "global.amazon.ergo-1.0", // both scopes
		"us.amazon.nova-pro-v1:0",      // geo only
		"global.cohere.command-r-v1:0", // global only
	}

	geo := pickProfiles(ids, ScopeGeo)
	want := map[string]string{
		"amazon.ergo-1.0":      "us.amazon.ergo-1.0",
		"amazon.nova-pro-v1:0": "us.amazon.nova-pro-v1:0",
	}
	if len(geo) != len(want) {
		t.Fatalf("geo picked %v, want %v", geo, want)
	}
	for base, pid := range want {
		if geo[base] != pid {
			t.Errorf("geo[%q] = %q, want %q", base, geo[base], pid)
		}
	}
	// Geo must never fall back to a global profile: global can route outside
	// the geography the user chose.
	if _, ok := geo["cohere.command-r-v1:0"]; ok {
		t.Error("geo scope must not offer a global-only profile")
	}

	glob := pickProfiles(ids, ScopeGlobal)
	want = map[string]string{
		"amazon.ergo-1.0":       "global.amazon.ergo-1.0",
		"amazon.nova-pro-v1:0":  "us.amazon.nova-pro-v1:0", // no global profile: geo is stricter, so allowed
		"cohere.command-r-v1:0": "global.cohere.command-r-v1:0",
	}
	if len(glob) != len(want) {
		t.Fatalf("global picked %v, want %v", glob, want)
	}
	for base, pid := range want {
		if glob[base] != pid {
			t.Errorf("global[%q] = %q, want %q", base, glob[base], pid)
		}
	}

	// Unknown scope behaves as the default (geo), never as global.
	if got := pickProfiles(ids, "")["amazon.ergo-1.0"]; got != "us.amazon.ergo-1.0" {
		t.Errorf("empty scope picked %q, want the geo profile", got)
	}
}

func TestUpstreamFor(t *testing.T) {
	cases := []struct {
		id        string
		anthropic bool
		want      string
	}{
		// Non-Anthropic models are pinned to Converse: LiteLLM routes models it
		// doesn't recognise to InvokeModel, which crashes on Claude Code's
		// block-list message content.
		{"us.amazon.ergo-1.0", false, "bedrock/converse/us.amazon.ergo-1.0"},
		{"amazon.nova-pro-v1:0", false, "bedrock/converse/amazon.nova-pro-v1:0"},
		// Anthropic keeps LiteLLM's own route (its thinking handling depends on it).
		{"us.anthropic.claude-opus-5-5", true, "bedrock/us.anthropic.claude-opus-5-5"},
	}
	for _, c := range cases {
		if got := upstreamFor(c.id, c.anthropic); got != c.want {
			t.Errorf("upstreamFor(%q, %v) = %q, want %q", c.id, c.anthropic, got, c.want)
		}
	}
}

func TestProfileLabel(t *testing.T) {
	cases := map[string]string{
		"us.amazon.ergo-1.0":        "US",
		"global.amazon.ergo-1.0":    "Global",
		"eu.amazon.nova-pro-v1:0":   "EU",
		"apac.amazon.nova-pro-v1:0": "APAC",
		"us-gov.anthropic.claude":   "US GovCloud",
	}
	for in, want := range cases {
		if got := profileLabel(in); got != want {
			t.Errorf("profileLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnrich(t *testing.T) {
	ergo := types.FoundationModelSummary{ModelId: aws.String("amazon.ergo-1.0"),
		InputModalities: []types.ModelModality{types.ModelModalityText}}
	m := enrich(Model{Upstream: "bedrock/converse/us.amazon.ergo-1.0"}, ergo)
	if m.MaxInputTokens != 1048576 || m.MaxOutputTokens != 131072 || m.Vision {
		t.Errorf("ergo enriched = %+v", m)
	}
	vl := types.FoundationModelSummary{ModelId: aws.String("qwen.qwen3-vl-235b-a22b"),
		InputModalities: []types.ModelModality{types.ModelModalityText, types.ModelModalityImage}}
	m = enrich(Model{Upstream: "bedrock/converse/qwen.qwen3-vl-235b-a22b"}, vl)
	if !m.Vision || m.MaxInputTokens != 256_000 {
		t.Errorf("qwen-vl enriched = %+v", m)
	}
}
