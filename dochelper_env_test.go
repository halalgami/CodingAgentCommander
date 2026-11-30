package main

import (
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
)

func TestHelperEnvForNative(t *testing.T) {
	m := config.Model{ID: "claude-haiku-4-5", Provider: config.ProviderAnthropic}
	env, err := helperEnvFor(m, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 1 || env["ANTHROPIC_MODEL"] != m.ID {
		t.Fatalf("native env = %v", env)
	}
}

func TestHelperEnvForRouted(t *testing.T) {
	m := config.Model{ID: "gpt-x", Provider: "openai"}
	env, err := helperEnvFor(m, 4000, "k")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := launch.RoutedEnv(m, 4000, "k")
	if err != nil {
		t.Fatal(err)
	}
	if env["ANTHROPIC_MODEL"] != ref["ANTHROPIC_MODEL"] || env["ANTHROPIC_MODEL"] != m.ID {
		t.Fatalf("model = %q, want %q", env["ANTHROPIC_MODEL"], ref["ANTHROPIC_MODEL"])
	}
	want := map[string]string{
		"ANTHROPIC_BASE_URL":      "http://localhost:4000",
		"ANTHROPIC_AUTH_TOKEN":    "k",
		"CLAUDE_CODE_MAX_RETRIES": "2",
	}
	for k, v := range want {
		if env[k] != v {
			t.Fatalf("%s = %q, want %q (env %v)", k, env[k], v, env)
		}
	}
}
