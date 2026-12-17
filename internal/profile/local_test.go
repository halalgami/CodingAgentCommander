package profile

import (
	"strings"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

func lrow(name string, size int64, roles ...string) config.Model {
	return config.Model{ID: config.LocalCatalogID(name), Label: name, Provider: config.ProviderOllamaLocal,
		Upstream: "ollama_chat/" + name, LocalRoles: roles, LocalChecked: true, LocalSize: size}
}

func TestResolveHelperLocal(t *testing.T) {
	h := config.Helper{Provider: config.HelperLocal}
	if _, ok := ResolveHelper(h, nil); ok {
		t.Error("no local rows resolved")
	}
	session := lrow("talk:8b", 1, "session")
	if _, ok := ResolveHelper(h, []config.Model{session}); ok {
		t.Error("a row without the helper role resolved")
	}
	big, small := lrow("big:12b", 9e9, "helper"), lrow("small:4b", 3e9, "helper")
	unchecked := lrow("tiny:1b", 1e9, "helper")
	unchecked.LocalChecked = false
	missing := lrow("gone:2b", 2e9, "helper")
	missing.Missing = true
	got, ok := ResolveHelper(h, []config.Model{big, unchecked, missing, small})
	if !ok || got.ID != small.ID {
		t.Errorf("picked %v (%v), want the smallest checked helper", got.ID, ok)
	}
	exp := config.Helper{Provider: config.HelperLocal, Model: big.ID}
	if got, ok := ResolveHelper(exp, []config.Model{big, small}); !ok || got.ID != big.ID {
		t.Errorf("explicit pick = %v %v", got.ID, ok)
	}
	expNoRole := config.Helper{Provider: config.HelperLocal, Model: session.ID}
	if _, ok := ResolveHelper(expNoRole, []config.Model{session}); ok {
		t.Error("an explicit local helper without the helper role resolved")
	}
}

func TestSummaryLocalHelperStaysOnMac(t *testing.T) {
	small := lrow("small:4b", 3e9, "helper")
	e := Effective{Profile: config.Profile{AWSGuard: true}, Helper: &small, ImageText: config.WhereMac, PDF: config.WhereMac}
	text := strings.Join(Summary(e), "\n")
	if strings.Contains(text, "images to this Mac") || strings.Contains(strings.ToLower(text), "leaves") && strings.Contains(text, "images to") {
		t.Errorf("a local helper was listed as leaving:\n%s", text)
	}
	if !strings.Contains(text, "this Mac") {
		t.Errorf("summary doesn't say the helper is on this Mac:\n%s", text)
	}
	if ProviderName(config.ProviderOllamaLocal) != "this Mac" {
		t.Errorf("ProviderName = %q", ProviderName(config.ProviderOllamaLocal))
	}
}
