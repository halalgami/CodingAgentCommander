package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/zalando/go-keyring"
)

// preflightApp is an App with one native and one keyed routed model, a capture
// host, a router that never starts LiteLLM, and a probe that returns res and
// counts its calls.
func preflightApp(t *testing.T, res router.ProbeResult) (*App, *captureHost, *int) {
	t.Helper()
	keyring.MockInit()
	if err := secrets.Set("OLLAMA_API_KEY", "k"); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.cfg = config.Config{
		TmuxSession:  "commander",
		DefaultModel: "claude-opus-5-5",
		Models: []config.Model{
			{ID: "claude-opus-5-5", Label: "Anthropic · Opus 5.5", Provider: config.ProviderAnthropic},
			{ID: "ollama-glm-5.3", Label: "Ollama · glm-5.3", Provider: config.ProviderOllama,
				Upstream: "ollama_chat/glm-5.3", KeyEnv: "OLLAMA_API_KEY"},
		},
	}
	ch := &captureHost{}
	a.host = ch
	a.router = router.NewController(4000)
	a.routerUp = func() error { return nil }
	calls := 0
	a.probe = func(ctx context.Context, modelID string) router.ProbeResult {
		calls++
		return res
	}
	return a, ch, &calls
}

func asPreflight(t *testing.T, err error) PreflightError {
	t.Helper()
	if err == nil {
		t.Fatal("expected a preflight error, got nil")
	}
	s, ok := strings.CutPrefix(err.Error(), PreflightPrefix)
	if !ok {
		t.Fatalf("error is not a preflight error: %v", err)
	}
	var pe PreflightError
	if jerr := json.Unmarshal([]byte(s), &pe); jerr != nil {
		t.Fatalf("preflight payload is not JSON: %v (%q)", jerr, s)
	}
	return pe
}

func TestLaunchBlocksOnFailedProbe(t *testing.T) {
	a, ch, _ := preflightApp(t, router.ProbeResult{Kind: router.ProbeBilling, Status: 402, Detail: "Payment required"})
	_, err := a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false)
	pe := asPreflight(t, err)
	if pe.Kind != "billing" || pe.ModelID != "ollama-glm-5.3" || pe.Detail != "Payment required" {
		t.Errorf("preflight = %+v", pe)
	}
	if !strings.Contains(pe.Title, "Ollama · glm-5.3") {
		t.Errorf("title does not name the model: %q", pe.Title)
	}
	if len(ch.launched) != 0 {
		t.Errorf("launched despite a failed check: %v", ch.launched)
	}
}

func TestLaunchAnywaySkipsTheProbe(t *testing.T) {
	a, ch, calls := preflightApp(t, router.ProbeResult{Kind: router.ProbeAuth, Status: 401})
	if _, err := a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, true); err != nil {
		t.Fatalf("LaunchSession(skipCheck): %v", err)
	}
	if *calls != 0 {
		t.Errorf("probe ran %d times with skipCheck", *calls)
	}
	if len(ch.launched) != 1 {
		t.Errorf("launched %d windows, want 1", len(ch.launched))
	}
}

func TestLaunchWarnsButProceedsWhenUnsure(t *testing.T) {
	a, ch, _ := preflightApp(t, router.ProbeResult{Kind: router.ProbeUnsure, Status: 429, Detail: "slow down"})
	info, err := a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false)
	if err != nil {
		t.Fatalf("LaunchSession: %v", err)
	}
	if len(ch.launched) != 1 {
		t.Errorf("launched %d windows, want 1", len(ch.launched))
	}
	if !strings.Contains(info.Warning, "couldn't confirm") || !strings.Contains(info.Warning, "slow down") {
		t.Errorf("warning = %q", info.Warning)
	}
}

func TestNativeLaunchIsNotProbed(t *testing.T) {
	a, _, calls := preflightApp(t, router.ProbeResult{Kind: router.ProbeAuth})
	if _, err := a.LaunchSession("/tmp/proj", "claude-opus-5-5", false, "", false, false); err != nil {
		t.Fatalf("LaunchSession: %v", err)
	}
	if *calls != 0 {
		t.Errorf("native launch probed %d times", *calls)
	}
}

func TestSuccessfulProbeIsCachedThenExpires(t *testing.T) {
	a, _, calls := preflightApp(t, router.ProbeResult{Kind: router.ProbeOK, Status: 200})
	for i := 0; i < 2; i++ {
		if _, err := a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false); err != nil {
			t.Fatalf("launch %d: %v", i, err)
		}
	}
	if *calls != 1 {
		t.Errorf("probe ran %d times in the cache window, want 1", *calls)
	}
	a.mu.Lock()
	a.preflightOK["ollama-glm-5.3"] = time.Now().Add(-preflightTTL - time.Second)
	a.mu.Unlock()
	if _, err := a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Errorf("expired cache not re-probed: %d calls", *calls)
	}
}

func TestFailedProbeIsNotCached(t *testing.T) {
	a, _, calls := preflightApp(t, router.ProbeResult{Kind: router.ProbeAuth, Status: 401})
	_, _ = a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false)
	_, _ = a.LaunchSession("/tmp/proj", "ollama-glm-5.3", false, "", false, false)
	if *calls != 2 {
		t.Errorf("probe ran %d times, want 2 (failures must re-check)", *calls)
	}
}

func TestSwapBlocksBeforeKillingTheOldWindow(t *testing.T) {
	a, ch, _ := preflightApp(t, router.ProbeResult{Kind: router.ProbeNoModel, Status: 404})
	a.sessions = map[string]*sessionRec{"@1": {Name: "p", Cwd: "/tmp/proj", Model: "claude-opus-5-5",
		Provider: config.ProviderAnthropic, Status: "active"}}
	_, err := a.SwapModel("@1", "ollama-glm-5.3", false)
	if pe := asPreflight(t, err); pe.Kind != "no_model" {
		t.Errorf("kind = %q", pe.Kind)
	}
	if len(ch.killed) != 0 {
		t.Errorf("old window killed by a blocked swap: %v", ch.killed)
	}
	if _, err := a.SwapModel("@1", "ollama-glm-5.3", true); err != nil {
		t.Fatalf("SwapModel(skipCheck): %v", err)
	}
	if len(ch.killed) != 1 {
		t.Errorf("swap anyway did not proceed: killed %v", ch.killed)
	}
}
