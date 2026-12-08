package main

// Capability profile bindings for the frontend (spec §6.4–6.5): list, save,
// delete, default, the launch panel's pre-fill and summary, and helper status.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/halalgami/CodingAgentCommander/internal/capability"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/extract"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
)

// ProfileView is one profile for the Capabilities drawer.
type ProfileView struct {
	Profile config.Profile `json:"profile"`
	BuiltIn bool           `json:"builtIn"`
	Default bool           `json:"default"`
	Folders []string       `json:"folders"` // folders that remember this profile
}

// ProfileSummaryView is "What this profile does" for one session model.
type ProfileSummaryView struct {
	Lines    []string `json:"lines"`
	Mismatch string   `json:"mismatch"`
	Native   bool     `json:"native"` // native Claude model: profiles don't apply
}

// HelperStatusView is one row of the Helpers list.
type HelperStatusView struct {
	Name   string `json:"name"`
	State  string `json:"state"` // ready | needs-setup | unavailable
	Detail string `json:"detail"`
}

// ListProfiles returns the built-ins then the user's profiles.
func (a *App) ListProfiles() []ProfileView {
	cfg := a.cfgSnapshot()
	def := profile.Resolve(cfg, "").ID
	folders := map[string][]string{}
	a.historyMu.Lock()
	for _, e := range loadProjectHistory().Projects {
		if e.Profile != "" {
			folders[e.Profile] = append(folders[e.Profile], e.Folder)
		}
	}
	a.historyMu.Unlock()
	var out []ProfileView
	for _, p := range profile.All(cfg) {
		f := folders[p.ID]
		if f == nil {
			f = []string{}
		}
		out = append(out, ProfileView{Profile: p, BuiltIn: profile.IsBuiltIn(p.ID), Default: p.ID == def, Folders: f})
	}
	return out
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// commitProfiles persists a config change to profiles, then refreshes the
// hook's per-session state (a profile's reasoning mode may have changed).
func (a *App) commitProfiles(fn func(*config.Config) error) error {
	a.mu.Lock()
	next := a.cfg
	next.Profiles = append([]config.Profile{}, a.cfg.Profiles...)
	if err := fn(&next); err != nil {
		a.mu.Unlock()
		return err
	}
	if a.configPath != "" {
		if err := config.Save(a.configPath, next); err != nil {
			a.mu.Unlock()
			return err
		}
	}
	a.cfg = next
	a.mu.Unlock()
	a.writeCapSessions()
	return nil
}

// SaveProfile creates or updates a user profile. Built-ins can't be changed
// (duplicate them instead); names must be non-empty and unique.
func (a *App) SaveProfile(p config.Profile) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("a profile needs a name")
	}
	if profile.IsBuiltIn(p.ID) {
		return fmt.Errorf("built-in profiles can't be changed; duplicate it instead")
	}
	return a.commitProfiles(func(c *config.Config) error {
		for _, q := range profile.All(*c) {
			if q.ID != p.ID && strings.EqualFold(q.Name, p.Name) {
				return fmt.Errorf("a profile named %q already exists", q.Name)
			}
		}
		if p.ID == "" {
			base := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(p.Name), "-"), "-")
			if base == "" {
				base = "profile"
			}
			id := base
			for n := 2; ; n++ {
				taken := false
				for _, q := range profile.All(*c) {
					if q.ID == id {
						taken = true
					}
				}
				if !taken {
					break
				}
				id = fmt.Sprintf("%s-%d", base, n)
			}
			p.ID = id
		}
		for i := range c.Profiles {
			if c.Profiles[i].ID == p.ID {
				c.Profiles[i] = p
				return nil
			}
		}
		c.Profiles = append(c.Profiles, p)
		return nil
	})
}

// DeleteProfile removes a user profile, forgets it for every folder, and
// resets the default if it was the default.
func (a *App) DeleteProfile(id string) error {
	if profile.IsBuiltIn(id) {
		return fmt.Errorf("built-in profiles can't be deleted")
	}
	if err := a.commitProfiles(func(c *config.Config) error {
		kept := c.Profiles[:0:0]
		for _, p := range c.Profiles {
			if p.ID != id {
				kept = append(kept, p)
			}
		}
		c.Profiles = kept
		if c.DefaultProfile == id {
			c.DefaultProfile = ""
		}
		return nil
	}); err != nil {
		return err
	}
	a.historyMu.Lock()
	defer a.historyMu.Unlock()
	h := loadProjectHistory()
	changed := false
	for i := range h.Projects {
		if h.Projects[i].Profile == id {
			h.Projects[i].Profile = ""
			changed = true
		}
	}
	if changed {
		return saveProjectHistory(h)
	}
	return nil
}

// SetDefaultProfile makes id the profile for folders without one.
func (a *App) SetDefaultProfile(id string) error {
	return a.commitProfiles(func(c *config.Config) error {
		for _, p := range profile.All(*c) {
			if p.ID == id {
				c.DefaultProfile = id
				return nil
			}
		}
		return fmt.Errorf("unknown profile %q", id)
	})
}

// LaunchProfile is the launch panel's pre-fill for a folder: on resume the
// last routed launch's profile, then the folder's remembered profile, then the
// default. Profiles that no longer exist fall through.
func (a *App) LaunchProfile(folder string, resume bool) string {
	cfg := a.cfgSnapshot()
	bound, last := a.folderProfile(folder)
	exists := func(id string) bool {
		for _, p := range profile.All(cfg) {
			if id != "" && p.ID == id {
				return true
			}
		}
		return false
	}
	if resume && exists(last) {
		return last
	}
	if exists(bound) {
		return bound
	}
	return profile.Resolve(cfg, "").ID
}

// ProfileSummary describes what profileID does for a session on modelID.
func (a *App) ProfileSummary(profileID, modelID string) ProfileSummaryView {
	cfg := a.cfgSnapshot()
	m := capModel(cfg, modelID)
	if modelID != "" && !m.IsRouted() && m.Provider != "" {
		return ProfileSummaryView{Lines: []string{}, Native: true}
	}
	e := profile.Effect(profile.Resolve(cfg, profileID), m, cfg.Models)
	return ProfileSummaryView{Lines: profile.Summary(e), Mismatch: profile.Mismatch(e)}
}

// HelperStatus reports what each helper needs, from local state only: stored
// keys, catalog rows and the platform. It never calls the network.
func (a *App) HelperStatus() []HelperStatusView {
	cfg := a.cfgSnapshot()
	has := func(ref string) bool { v, err := secrets.Get(ref); return err == nil && v != "" }
	row := func(name string, ok bool, ready, missing string) HelperStatusView {
		if ok {
			return HelperStatusView{Name: name, State: "ready", Detail: ready}
		}
		return HelperStatusView{Name: name, State: "needs-setup", Detail: missing}
	}
	var out []HelperStatusView
	if extract.Available() {
		out = append(out, HelperStatusView{Name: "macOS OCR & PDF", State: "ready", Detail: "Built into macOS; runs on this Mac."})
	} else {
		out = append(out, HelperStatusView{Name: "macOS OCR & PDF", State: "unavailable", Detail: "Needs macOS."})
	}
	ollamaKey := has(config.OllamaKeyEnv)
	vis, okV := profile.ResolveHelper(config.Helper{Provider: config.ProviderOllama}, cfg.Models)
	out = append(out, row("Ollama Cloud vision", ollamaKey && okV, "Uses "+vis.Label+".",
		"Needs an Ollama key and an Ollama model with vision (Models → Discover)."))
	awsKeys := has(config.AWSAccessKeyEnv) && has(config.AWSSecretKeyEnv)
	bv, okB := profile.ResolveHelper(config.Helper{Provider: config.ProviderBedrock}, cfg.Models)
	out = append(out, row("Bedrock vision", awsKeys && okB, "Uses "+bv.Label+".",
		"Needs AWS keys and Qwen3-VL in Models (Bedrock → Discover)."))
	out = append(out, row("Ollama search", ollamaKey, "Uses the Ollama key; queries go to ollama.com.", "Needs an Ollama key."))
	region := "us-east-1"
	if p, ok := cfg.ProviderByType(config.ProviderBedrock); ok && p.Region != "" {
		region = p.Region
	}
	switch {
	case !awsKeys:
		out = append(out, HelperStatusView{Name: "AgentCore search", State: "needs-setup", Detail: "Needs AWS keys and the bedrock-agentcore:InvokeWebSearch permission."})
	case !capability.AgentCoreRegionSupported(region):
		out = append(out, HelperStatusView{Name: "AgentCore search", State: "unavailable", Detail: "Not offered in " + region + "."})
	default:
		out = append(out, HelperStatusView{Name: "AgentCore search", State: "ready", Detail: "Region " + region + "; needs the bedrock-agentcore:InvokeWebSearch permission."})
	}
	out = append(out, HelperStatusView{Name: "Local models", State: "needs-setup", Detail: "Coming with local models (phase D)."})
	return out
}
