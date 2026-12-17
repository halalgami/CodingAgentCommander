package main

import (
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
)

// helperEnvFor builds the environment the doc helper's claude call runs with:
// native Anthropic models get just ANTHROPIC_MODEL, routed models go through
// the local LiteLLM proxy.
func helperEnvFor(m config.Model, port int, masterKey string) (map[string]string, error) {
	if m.IsRouted() {
		return launch.RoutedEnv(m, port, masterKey)
	}
	return launch.Env(m)
}

// helperEnv is helperEnvFor for the running app: a routed model first makes
// sure the router is up, then reads its port and the per-run master key the
// same way startSession does.
func (a *App) helperEnv(m config.Model) (map[string]string, error) {
	if err := a.ensureLocal(m); err != nil {
		return nil, err
	}
	if !m.IsRouted() {
		return helperEnvFor(m, 0, "")
	}
	if err := a.ensureRouter(); err != nil {
		return nil, err
	}
	return helperEnvFor(m, a.router.Port, a.masterKey)
}
