package main

import (
	"strings"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
)

func localApp(t *testing.T, rows ...config.Model) *App {
	t.Helper()
	a := newProviderTestApp(t)
	a.cfg.Providers = append(a.cfg.Providers, config.Provider{Type: config.ProviderOllamaLocal})
	a.cfg.Models = append(a.cfg.Models, rows...)
	return a
}

func localRowFor(name string, roles ...string) config.Model {
	return config.Model{ID: config.LocalCatalogID(name), Label: name, Provider: config.ProviderOllamaLocal,
		Upstream: config.OllamaUpstreamPrefix + name, NumCtx: 65536, LocalRoles: roles, LocalChecked: true}
}

func TestListProvidersLocalActiveWithoutKey(t *testing.T) {
	a := localApp(t)
	var found bool
	for _, p := range a.ListProviders() {
		if p.Type == config.ProviderOllamaLocal {
			found = true
			if !p.Defined || !p.Active {
				t.Errorf("local provider = %+v, want defined and active", p)
			}
		}
	}
	if !found {
		t.Fatal("ollama-local not listed")
	}
	for _, k := range a.KeyStatus() {
		t.Errorf("a key slot appeared for a keyless provider: %+v", k)
	}
}

func TestMergeLocalRows(t *testing.T) {
	a := localApp(t, localRowFor("gone:1b", "session"), localRowFor("kept:8b", "session"))
	found := []ollama.Model{
		{ID: "kept:8b", Capabilities: []string{"completion", "tools"}},
		{ID: "new:4b", Capabilities: []string{"completion", "vision"}},
		{ID: "glm-5.3:cloud", Remote: true},
	}
	infos := map[string]ollama.Info{
		"new:4b": {Capabilities: []string{"completion", "vision"}, ContextLength: 32768,
			Arch: &ollama.Arch{Blocks: 2, KVSum: 2, KeyLen: 64, ValLen: 64, CtxLen: 32768}},
		"glm-5.3:cloud": {Remote: true},
	}
	if err := a.mergeLocalRows(found, infos); err != nil {
		t.Fatal(err)
	}
	get := func(name string) (config.Model, bool) { return a.cfg.Model(config.LocalCatalogID(name)) }
	if m, _ := get("gone:1b"); !m.Missing || m.Retired {
		t.Errorf("vanished row = %+v, want Missing and not Retired", m)
	}
	if m, _ := get("kept:8b"); m.Missing || !m.LocalChecked || strings.Join(m.Capabilities, ",") != "completion,tools" {
		t.Errorf("kept row = %+v", m)
	}
	n, ok := get("new:4b")
	if !ok || n.LocalChecked || len(n.LocalRoles) != 0 || n.NumCtx != 32768 || n.Upstream != "ollama_chat/new:4b" {
		t.Errorf("new row = %+v (ok=%v), want unchecked, no roles, num_ctx capped at 32768", n, ok)
	}
	if _, ok := get("glm-5.3:cloud"); ok {
		t.Error("a cloud model behind the local daemon was added as local")
	}
	// An empty listing is legitimate for a local runtime: everything Missing.
	if err := a.mergeLocalRows(nil, nil); err != nil {
		t.Fatalf("empty listing refused: %v", err)
	}
	if m, _ := get("kept:8b"); !m.Missing {
		t.Error("empty listing should mark rows Missing")
	}
}

func TestUnlaunchableLocalModelRefused(t *testing.T) {
	helperOnly := localRowFor("eyes:4b", "helper")
	a := localApp(t, helperOnly)
	if _, err := a.launchWith(t.TempDir(), helperOnly.ID, false, true, nil, "", false); err == nil || !strings.Contains(err.Error(), "hasn't passed the session check") {
		t.Fatalf("launch err = %v", err)
	}
	if _, err := a.SwapModel("w-none", helperOnly.ID, true); err == nil || !strings.Contains(err.Error(), "hasn't passed the session check") {
		t.Fatalf("swap err = %v", err)
	}
	if _, err := a.startSession(t.TempDir(), helperOnly, nil, ""); err == nil || !strings.Contains(err.Error(), "hasn't passed the session check") {
		t.Fatalf("startSession err = %v", err)
	}
}

func TestConfigCarriesLaunchableAndModelsCarriesLocalFields(t *testing.T) {
	ok, helper := localRowFor("good:8b", "session"), localRowFor("eyes:4b", "helper")
	helper.LocalFail = "no tool calls"
	helper.LocalSize = 123
	a := localApp(t, ok, helper)
	got := map[string]ModelInfo{}
	for _, m := range a.Config() {
		got[m.ID] = m
	}
	if !got[ok.ID].Launchable || got[helper.ID].Launchable {
		t.Errorf("launchable: good=%v helper=%v", got[ok.ID].Launchable, got[helper.ID].Launchable)
	}
	if !got["claude-opus-5-5"].Launchable && len(a.cfg.Models) > 2 {
		// native rows are always launchable
		for _, m := range a.Config() {
			if m.Provider == config.ProviderAnthropic && !m.Launchable {
				t.Errorf("native %s not launchable", m.ID)
			}
		}
	}
	for _, d := range a.Models() {
		if d.ID == helper.ID {
			if strings.Join(d.LocalRoles, ",") != "helper" || !d.LocalChecked || d.LocalFail != "no tool calls" || d.LocalSize != 123 || d.NumCtx != 65536 {
				t.Errorf("detail = %+v", d)
			}
		}
	}
}
