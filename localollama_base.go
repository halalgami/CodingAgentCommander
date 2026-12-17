package main

import (
	"fmt"
	"net/http"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
)

// localBase is the running local Ollama's base URL from the last check, ""
// before any; ResolveModel then uses the default. Never a network call.
func (a *App) localBase() string {
	a.lo.mu.Lock()
	rt := a.lo.rt
	a.lo.mu.Unlock()
	if rt == nil {
		return ""
	}
	return rt.Base()
}

// refuseUnlaunchable stops a model on this machine that hasn't passed the
// session check from starting a session, whatever path asked.
func refuseUnlaunchable(m config.Model) error {
	if config.Launchable(m) {
		return nil
	}
	name := m.Label
	if name == "" {
		name = m.ID
	}
	switch {
	case m.Missing:
		return fmt.Errorf("%s is no longer on this Mac", name)
	case config.IsOllamaCloudTag(m.Upstream):
		return fmt.Errorf("%s runs on Ollama Cloud, not this Mac", name)
	}
	return fmt.Errorf("%s hasn't passed the session check", name)
}

// DiscoverLocalModels lists what the local Ollama has, adding new models as
// unchecked rows (no roles until Test) and marking vanished ones Missing.
// Cloud models served through the local daemon are skipped.
func (a *App) DiscoverLocalModels() ([]OllamaModel, error) {
	a.mu.Lock()
	_, ok := a.cfg.ProviderByType(config.ProviderOllamaLocal)
	a.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("define Ollama · this Mac first")
	}
	base := a.localBase()
	if base == "" {
		base = config.OllamaLocalDefaultBase
	}
	found, err := ollama.ListModels(a.ctx, base)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, m := range found {
		if !m.Remote {
			names = append(names, m.ID)
		}
	}
	infos := ollama.ShowAll(a.ctx, base, names)
	if err := a.mergeLocalRows(found, infos); err != nil {
		return nil, err
	}
	out := []OllamaModel{}
	for _, m := range found {
		if m.Remote || infos[m.ID].Remote {
			continue
		}
		up := config.NormalizeOllamaUpstream(m.ID)
		om := OllamaModel{ID: config.LocalCatalogID(m.ID), Label: m.ID, Upstream: up, Capabilities: m.Capabilities}
		if info, ok := infos[m.ID]; ok {
			om.ContextLength, om.ThinkingLevels, om.ThinkingDefault = info.ContextLength, info.ThinkingLevels, info.ThinkingDefault
		}
		out = append(out, om)
	}
	return out, nil
}

// localDefaultContext is the context a model found by Discover starts with,
// until Task 8's fit check replaces it: 65,536 capped at what it was trained
// for.
func localDefaultContext(info ollama.Info) int {
	ctx := 65536
	if info.Arch != nil && info.Arch.CtxLen > 0 && info.Arch.CtxLen < ctx {
		ctx = info.Arch.CtxLen
	} else if info.ContextLength > 0 && info.ContextLength < ctx {
		ctx = info.ContextLength
	}
	return ctx
}

// mergeLocalRows applies a local listing. Unlike Ollama Cloud's merge, an
// empty listing is legitimate (nothing pulled yet) and a vanished model is
// Missing, not Retired. Persists before committing.
func (a *App) mergeLocalRows(found []ollama.Model, infos map[string]ollama.Info) error {
	listed := map[string]ollama.Model{}
	for _, f := range found {
		if f.Remote || infos[f.ID].Remote || config.IsOllamaCloudTag(f.ID) {
			continue
		}
		listed[ollamaName(f.ID)] = f
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	have := map[string]bool{}
	for i, m := range next.Models {
		if m.Provider != config.ProviderOllamaLocal {
			continue
		}
		name := ollamaName(m.Upstream)
		have[name] = true
		row := &next.Models[i]
		f, ok := listed[name]
		row.Missing = !ok
		if !ok {
			continue
		}
		if info, ok := infos[f.ID]; ok && len(info.Capabilities) > 0 {
			row.Capabilities = append([]string(nil), info.Capabilities...)
			row.ThinkingLevels, row.ThinkingDefault = append([]string(nil), info.ThinkingLevels...), info.ThinkingDefault
		} else if len(f.Capabilities) > 0 {
			row.Capabilities = append([]string(nil), f.Capabilities...)
		}
	}
	for name, f := range listed {
		if have[name] {
			continue
		}
		info := infos[f.ID]
		caps := info.Capabilities
		if len(caps) == 0 {
			caps = f.Capabilities
		}
		next.Models = append(next.Models, config.Model{
			ID: config.LocalCatalogID(f.ID), Label: f.ID, Provider: config.ProviderOllamaLocal,
			Upstream: config.NormalizeOllamaUpstream(f.ID), Capabilities: append([]string(nil), caps...),
			ThinkingLevels: info.ThinkingLevels, ThinkingDefault: info.ThinkingDefault,
			MaxInputTokens: info.ContextLength, NumCtx: localDefaultContext(info),
			LocalKVPerToken: localollama.KVPerToken(info.Arch),
		})
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// httpClient is the client used for long local pulls: no overall timeout
// (a pull can take an hour), cancelled through its context instead.
type httpClient = http.Client

var defaultLongClient = &http.Client{}
