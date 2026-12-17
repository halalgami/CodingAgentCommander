package launch

import (
	"fmt"
	"strconv"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// LocalMaxOutput is the reply cap for models on this machine (Phase D).
const LocalMaxOutput = "8192"

// RoutedEnv builds the env for a session that goes through the local LiteLLM
// proxy. It requires a non-anthropic (routed) model.
func RoutedEnv(m config.Model, port int, masterKey string) (map[string]string, error) {
	if !m.IsRouted() {
		return nil, fmt.Errorf("model %q is native anthropic; use Env, not RoutedEnv", m.ID)
	}
	env := map[string]string{
		EnvBaseURL:   fmt.Sprintf("http://localhost:%d", port),
		EnvAuthToken: masterKey,
		EnvModel:     m.ID,
		// Bound Claude Code's retry ladder: unbounded, a rejected key or an
		// upstream 500 stalls the session for ~250s with no output.
		EnvMaxRetries: RoutedMaxRetries,
		// Every helper role runs on the session's model (AWS's Claude Code
		// recipe for Ergo does the same). FORCE also overrides a subagent
		// definition naming a model the proxy does not serve.
		EnvSubagentModel: m.ID,
		EnvSubagentForce: "1",
		EnvMaxContext:    strconv.Itoa(m.ContextWindow()),
	}
	if m.Provider == config.ProviderOllamaLocal {
		env[EnvMaxOutput] = LocalMaxOutput
	}
	for _, t := range helperTiers {
		env[tierEnv(t, "")] = m.ID
		env[tierEnv(t, "_DESCRIPTION")] = "Routed by Commander (" + m.Provider + ")"
		if m.Label != "" {
			env[tierEnv(t, "_NAME")] = m.Label
		}
	}
	return env, nil
}
