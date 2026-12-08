package router

import (
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

func TestEffortMapErgo(t *testing.T) {
	models := []config.Model{
		{ID: "ergo", Provider: "bedrock", Upstream: "bedrock/converse/us.amazon.ergo-1.0"},
		{ID: "claude", Provider: "bedrock", Upstream: "bedrock/us.anthropic.claude-opus-5-5"},
		{ID: "glm", Provider: "ollama-cloud", Upstream: "ollama_chat/glm-5.3"},
		{ID: "opus", Provider: "anthropic"},
	}
	m := EffortMap(models)
	if len(m) != 1 {
		t.Fatalf("EffortMap = %v, want only the Ergo entry", m)
	}
	e, ok := m["ergo"]
	if !ok {
		t.Fatal("ergo missing")
	}
	if e.Style != string(config.EffortReasoningObject) {
		t.Errorf("style = %q", e.Style)
	}
	// Ergo publishes exactly Claude Code's five levels (E6): identity.
	for _, l := range []string{"low", "medium", "high", "xhigh", "max"} {
		if e.Levels[l] != l {
			t.Errorf("levels[%s] = %v, want identity", l, e.Levels[l])
		}
	}
	if e.Levels["default"] != "medium" {
		t.Errorf("default = %v, want medium (AWS's examples)", e.Levels["default"])
	}
	if e.MinOutput != 8192 {
		t.Errorf("min_output = %d, want 8192 (AWS: at least 8,192 output tokens)", e.MinOutput)
	}
}

// Bedrock gpt-oss honours additionalModelRequestFields.reasoning_effort
// (3 runs: low 142-249 output tokens, high 2510-4728); its card documents
// low, medium, high.
func TestEffortMapGptOss(t *testing.T) {
	m := EffortMap([]config.Model{{ID: "gptoss", Provider: "bedrock", Upstream: "bedrock/openai.gpt-oss-120b-1:0"}})
	e, ok := m["gptoss"]
	if !ok {
		t.Fatal("gpt-oss missing")
	}
	if e.Style != string(config.EffortReasoningEffortField) {
		t.Errorf("style = %q", e.Style)
	}
	want := map[string]string{"low": "low", "medium": "medium", "high": "high", "xhigh": "high", "max": "high", "default": "medium"}
	for k, v := range want {
		if e.Levels[k] != v {
			t.Errorf("levels[%s] = %v, want %s", k, e.Levels[k], v)
		}
	}
	if e.MinOutput != 0 {
		t.Errorf("min_output = %d, want none (no documented floor)", e.MinOutput)
	}
}

// Off is false where the model publishes it, else its lowest published level
// (B-E8: false is ignored there and the lowest level costs the same).
func TestEffortMapOllamaOffValue(t *testing.T) {
	models := []config.Model{
		{ID: "kimi", Provider: "ollama-cloud", Upstream: "ollama_chat/kimi-k3", ThinkingLevels: []string{"off", "low", "high", "max"}},
		{ID: "glm", Provider: "ollama-cloud", Upstream: "ollama_chat/glm-5.3", ThinkingLevels: []string{"low", "high", "max"}},
		{ID: "gptoss", Provider: "ollama-cloud", Upstream: "ollama_chat/gpt-oss:120b", ThinkingLevels: []string{"low", "medium", "high"}},
		{ID: "k26", Provider: "ollama-cloud", Upstream: "ollama_chat/kimi-k2.6", ThinkingLevels: []string{"off", "on"}},
	}
	m := EffortMap(models)
	want := map[string]any{"kimi": false, "glm": "low", "gptoss": "low", "k26": false}
	for id, v := range want {
		e, ok := m[id]
		if !ok {
			t.Errorf("%s missing", id)
			continue
		}
		if e.Style != string(config.EffortOllamaThink) || !e.HasOff || e.Off != v {
			t.Errorf("%s: style %q hasOff %v off %v, want off %v", id, e.Style, e.HasOff, e.Off, v)
		}
	}
}

// Follow (spec §6.3): each Claude level maps to the highest published level at
// or below it, else the lowest; default is the mapping of medium.
func TestEffortMapOllamaFollow(t *testing.T) {
	m := EffortMap([]config.Model{
		{ID: "glm", Provider: "ollama-cloud", Upstream: "ollama_chat/glm-5.3", ThinkingLevels: []string{"low", "high", "max"}},
		{ID: "gptoss", Provider: "ollama-cloud", Upstream: "ollama_chat/gpt-oss:120b", ThinkingLevels: []string{"low", "medium", "high"}},
		{ID: "maxonly", Provider: "ollama-cloud", Upstream: "ollama_chat/x", ThinkingLevels: []string{"high", "max"}},
	})
	cases := map[string]map[string]any{
		"glm":     {"low": "low", "medium": "low", "high": "high", "xhigh": "high", "max": "max", "default": "low"},
		"gptoss":  {"low": "low", "medium": "medium", "high": "high", "xhigh": "high", "max": "high", "default": "medium"},
		"maxonly": {"low": "high", "medium": "high", "high": "high", "xhigh": "high", "max": "max", "default": "high"},
	}
	for id, want := range cases {
		for k, v := range want {
			if got := m[id].Levels[k]; got != v {
				t.Errorf("%s levels[%s] = %v, want %v", id, k, got, v)
			}
		}
	}
}

func TestEffortMapOllamaOnOff(t *testing.T) {
	m := EffortMap([]config.Model{
		{ID: "k26", Provider: "ollama-cloud", Upstream: "ollama_chat/kimi-k2.6", ThinkingLevels: []string{"off", "on"}},
		{ID: "onlyon", Provider: "ollama-cloud", Upstream: "ollama_chat/x", ThinkingLevels: []string{"on"}},
	})
	for _, id := range []string{"k26", "onlyon"} {
		for _, k := range []string{"low", "medium", "high", "xhigh", "max", "default"} {
			if m[id].Levels[k] != true {
				t.Errorf("%s levels[%s] = %v, want true", id, k, m[id].Levels[k])
			}
		}
	}
	if !m["k26"].HasOff || m["k26"].Off != false {
		t.Errorf("k26 off: %+v", m["k26"])
	}
	// Only "on": follow sends true; off has nothing to send (the config's
	// think:false pin applies), so HasOff is false.
	if m["onlyon"].HasOff {
		t.Errorf("onlyon: %+v", m["onlyon"])
	}
}

func TestEffortMapOllamaNoLevels(t *testing.T) {
	models := []config.Model{
		{ID: "mistral", Provider: "ollama-cloud", Upstream: "ollama_chat/mistral-large-4"},
	}
	if m := EffortMap(models); len(m) != 0 {
		t.Errorf("EffortMap = %v, want no entries (the think:false pin applies)", m)
	}
}
