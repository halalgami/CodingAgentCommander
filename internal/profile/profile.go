// Package profile resolves capability profiles: which profile applies, what it
// means for one session model (overrides and the AWS guard applied), and how
// to describe that in plain language.
package profile

import (
	"sort"
	"strings"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// Reasons a job is not done, as shown to the user and the model.
const (
	BlockedOff   = "off"
	BlockedGuard = "blocked by the AWS guard"
	BlockedSetup = "needs setup"
)

func find(ps []config.Profile, id string) (config.Profile, bool) {
	for _, p := range ps {
		if p.ID == id {
			return p, true
		}
	}
	return config.Profile{}, false
}

// Resolve returns the profile with this id. An empty or unknown id gives the
// config's default profile, and an unknown default gives DefaultID.
func Resolve(cfg config.Config, id string) config.Profile {
	all := All(cfg)
	if p, ok := find(all, id); ok && id != "" {
		return p
	}
	if p, ok := find(all, cfg.DefaultProfile); ok && cfg.DefaultProfile != "" {
		return p
	}
	p, _ := find(all, DefaultID)
	return p
}

func hasCap(m config.Model, c string) bool {
	for _, x := range m.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

// ResolveHelper finds the catalog model a helper names. An empty Model picks
// the provider's preferred image model: kimi-k3 on Ollama Cloud (else the
// first model reporting vision, by ID), Qwen3-VL on Bedrock. Retired rows are
// never picked. "local" picks a model on this machine that passed the image
// check (the helper role): the named one, else the smallest.
func ResolveHelper(h config.Helper, catalog []config.Model) (config.Model, bool) {
	if h.Provider == config.HelperLocal {
		return resolveLocalHelper(h, catalog)
	}
	var cands []config.Model
	for _, m := range catalog {
		if m.Retired || m.Provider != h.Provider {
			continue
		}
		if h.Model != "" {
			if m.ID == h.Model {
				return m, true
			}
			continue
		}
		cands = append(cands, m)
	}
	if h.Model != "" {
		return config.Model{}, false
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].ID < cands[j].ID })
	switch h.Provider {
	case config.ProviderOllama:
		for _, m := range cands {
			if m.ID == "ollama-kimi-k3" {
				return m, true
			}
		}
		for _, m := range cands {
			if hasCap(m, "vision") {
				return m, true
			}
		}
	case config.ProviderBedrock:
		for _, m := range cands {
			if strings.Contains(m.Upstream, "qwen.qwen3-vl") {
				return m, true
			}
		}
	}
	return config.Model{}, false
}

func resolveLocalHelper(h config.Helper, catalog []config.Model) (config.Model, bool) {
	var best config.Model
	found := false
	for _, m := range catalog {
		if m.Provider != config.ProviderOllamaLocal || !m.LocalChecked || m.Missing || !m.HasLocalRole("helper") {
			continue
		}
		if h.Model != "" {
			if m.ID == h.Model {
				return m, true
			}
			continue
		}
		if !found || m.LocalSize < best.LocalSize || (m.LocalSize == best.LocalSize && m.ID < best.ID) {
			best, found = m, true
		}
	}
	return best, found
}

// Effective is a profile as it applies to one session model.
type Effective struct {
	Profile   config.Profile
	Model     config.Model
	ImageText config.Where
	PDF       config.Where
	// OnlyLowText: describe only images whose OCR text is short.
	OnlyLowText bool
	// Helper is the image model to use, or nil; HelperBlocked says why not.
	Helper        *config.Model
	HelperBlocked string
	// Search is the backend that runs ("off" when none); SearchBlocked says why.
	Search        string
	SearchBlocked string
	Reasoning     string
}

func applyOverride(p config.Profile, modelID string) config.Profile {
	for _, o := range p.Overrides {
		if o.Model != modelID {
			continue
		}
		if o.ImageText != nil {
			p.ImageText = *o.ImageText
		}
		if o.ImageHelper != nil {
			p.ImageHelper = *o.ImageHelper
		}
		if o.HelperOnlyLowText != nil {
			p.HelperOnlyLowText = *o.HelperOnlyLowText
		}
		if o.PDF != nil {
			p.PDF = *o.PDF
		}
		if o.Search != nil {
			p.Search = *o.Search
		}
		if o.Reasoning != nil {
			p.Reasoning = *o.Reasoning
		}
	}
	return p
}

// Effect applies the profile's overrides for m, then the AWS guard: in a
// Bedrock session with the guard on, only Bedrock (or this Mac) may describe
// images and only AgentCore may search.
func Effect(p config.Profile, m config.Model, catalog []config.Model) Effective {
	q := applyOverride(p, m.ID)
	e := Effective{
		Profile: p, Model: m, ImageText: q.ImageText, PDF: q.PDF,
		OnlyLowText: q.HelperOnlyLowText, Reasoning: q.Reasoning, Search: q.Search,
	}
	if e.Reasoning == "" {
		e.Reasoning = config.ReasoningOff
	}
	guarded := q.AWSGuard && m.Provider == config.ProviderBedrock

	switch hp := q.ImageHelper.Provider; {
	case hp == "":
		e.HelperBlocked = BlockedOff
	case guarded && hp != config.ProviderBedrock && hp != config.HelperLocal:
		e.HelperBlocked = BlockedGuard
	default:
		if h, ok := ResolveHelper(q.ImageHelper, catalog); ok {
			e.Helper = &h
		} else {
			e.HelperBlocked = BlockedSetup
		}
	}

	switch {
	case e.Search == "" || e.Search == config.SearchOff:
		e.Search, e.SearchBlocked = config.SearchOff, BlockedOff
	case guarded && e.Search != config.SearchAgentCore:
		e.Search, e.SearchBlocked = config.SearchOff, BlockedGuard
	}
	return e
}
