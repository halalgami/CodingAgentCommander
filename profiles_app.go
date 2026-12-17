package main

// Capability profile bindings for the frontend (spec §6.4–6.5): list, save,
// delete, default, the launch panel's pre-fill and summary, and helper status.

import (
	"fmt"
	"regexp"
	"strconv"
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
	// Ollama on this machine: when a local session model and a local helper
	// won't fit in memory together, and the one-request-at-a-time note.
	MemoryWarning  string `json:"memoryWarning"`
	LocalQueueNote string `json:"localQueueNote"`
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
	v := ProfileSummaryView{Lines: profile.Summary(e), Mismatch: profile.Mismatch(e)}
	if m.Provider == config.ProviderOllamaLocal {
		v.LocalQueueNote, v.MemoryWarning = a.localNotes(m, e.Helper)
	}
	return v
}

// localNotes: the one-request-at-a-time note for a local session model, and
// the memory warning when its local helper won't fit alongside it. Cached
// runtime state and config only.
func (a *App) localNotes(m config.Model, helper *config.Model) (queue, memory string) {
	rt := a.localRT()
	queue = "Runs one request at a time on this Mac: subagents and the image helper wait their turn."
	if n, err := strconv.Atoi(strings.TrimSpace(rt.Getenv("OLLAMA_NUM_PARALLEL"))); err == nil && n > 1 && !rt.Cached().Managed {
		queue = fmt.Sprintf("The memory estimate assumes Ollama answers one request at a time; this Mac is set to %d (OLLAMA_NUM_PARALLEL), which needs more memory.", n)
	}
	if helper == nil || helper.Provider != config.ProviderOllamaLocal {
		return queue, ""
	}
	need := func(x config.Model) int64 { return x.LocalSize + x.LocalKVPerToken*int64(x.NumCtx) }
	total := need(m) + need(*helper) + 2<<30 // shared overhead + the helper's projector
	budget := a.localBudget()
	if budget <= 0 || total <= budget {
		return queue, ""
	}
	gb := func(n int64) string { return strconv.FormatFloat(float64(n)/1e9, 'f', 1, 64) }
	memory = fmt.Sprintf("%s and %s together need %s GB; this Mac allows about %s GB for models. Expect slowdowns or failed requests.",
		m.Label, helper.Label, gb(total), gb(budget))
	return queue, memory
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
	out = append(out, a.localHelperStatus(cfg))
	return out
}

// localHelperStatus is the "Local models" row, from cached runtime state and
// config only (no probe).
func (a *App) localHelperStatus(cfg config.Config) HelperStatusView {
	const name = "Local models"
	rt := a.localRT()
	switch rt.Platform() {
	case "intel":
		return HelperStatusView{Name: name, State: "unavailable", Detail: "Needs an Apple Silicon Mac."}
	}
	st := rt.Cached()
	if st.TooOld {
		return HelperStatusView{Name: name, State: "unavailable", Detail: "Ollama " + st.Version + " is too old; update it."}
	}
	h, ok := profile.ResolveHelper(config.Helper{Provider: config.HelperLocal}, cfg.Models)
	if !ok {
		return HelperStatusView{Name: name, State: "needs-setup", Detail: "Add a model on this Mac that passes the image test (Capabilities → Models on this Mac)."}
	}
	if !st.Found && !rt.HasInstall() {
		return HelperStatusView{Name: name, State: "needs-setup", Detail: "Install Ollama (Providers → Ollama · this Mac)."}
	}
	if st.Platform != "" && !st.Found {
		// Known stopped (the last probe found nothing); never probes here.
		return HelperStatusView{Name: name, State: "stopped", Detail: "Uses " + h.Label + " on this Mac. Ollama isn't running: it starts when a session needs it."}
	}
	return HelperStatusView{Name: name, State: "ready", Detail: "Uses " + h.Label + " on this Mac."}
}
