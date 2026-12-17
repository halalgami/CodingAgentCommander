package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/router"
)

// preflightTTL is how long a successful probe vouches for a model. Long enough
// that launching several sessions in a row pays for one probe, short enough
// that a key revoked or a balance run dry is caught on the next launch.
const preflightTTL = 10 * time.Minute

// preflightTimeout bounds one probe. Past it the result is "unsure", which
// warns rather than blocks — a slow provider is not a broken one.
const preflightTimeout = 15 * time.Second

// PreflightPrefix marks a blocked launch in the error string Wails hands the
// frontend, which parses the JSON after it to offer "Launch anyway".
const PreflightPrefix = "preflight:"

// PreflightError is a launch or swap stopped by a failed probe of a routed
// model. Kind is a router.ProbeKind; Title is the plain-English reason and
// Detail the provider's own (trimmed) message.
type PreflightError struct {
	ModelID string `json:"modelID"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Status  int    `json:"status"`
}

func (e PreflightError) Error() string {
	b, _ := json.Marshal(e)
	return PreflightPrefix + string(b)
}

// defaultProbe probes through the running router. routerUp has already run.
func (a *App) defaultProbe(ctx context.Context, modelID string) router.ProbeResult {
	return router.Probe(ctx, a.router.Port, a.masterKey, modelID)
}

// preflight checks that routed model m actually answers through the proxy:
// a 1-token request that reaches the provider. Native models are skipped —
// Claude Code owns their login. Returns a PreflightError when the launch should
// stop, or a non-empty warning when the check could not tell (rate limit,
// timeout, an error it does not recognise) and the launch should go ahead.
//
// Only successes are cached: a failure must be re-checked every time, or
// fixing the key would not take effect until the cache expired.
func (a *App) preflight(m config.Model) (warning string, err error) {
	if !m.IsRouted() {
		return "", nil
	}
	a.mu.Lock()
	ok, cached := a.preflightOK[m.ID]
	a.mu.Unlock()
	if cached && a.now().Sub(ok) < preflightTTL {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), preflightTimeout)
	defer cancel()
	res := a.probe(ctx, m.ID)
	name := m.Label
	if name == "" {
		name = m.ID
	}
	switch {
	case res.Kind == router.ProbeOK:
		a.mu.Lock()
		a.preflightOK[m.ID] = a.now()
		a.mu.Unlock()
		return "", nil
	case res.Kind.Blocks():
		return "", PreflightError{ModelID: m.ID, Kind: string(res.Kind), Title: preflightTitle(res.Kind, name),
			Detail: res.Detail, Status: res.Status}
	}
	w := fmt.Sprintf("Launched %s, but couldn't confirm it works", name)
	if res.Detail != "" {
		w += ": " + res.Detail
	}
	return w, nil
}

func preflightTitle(k router.ProbeKind, name string) string {
	switch k {
	case router.ProbeAuth:
		return fmt.Sprintf("The provider rejected the key for %s. Check it in Providers.", name)
	case router.ProbeBilling:
		return fmt.Sprintf("%s is out of credit or over its plan limit.", name)
	case router.ProbeNoModel:
		return fmt.Sprintf("The provider has no model %s, or this account can't use it.", name)
	case router.ProbeUnreachable:
		return fmt.Sprintf("Can't reach the provider for %s. Check its endpoint.", name)
	}
	return fmt.Sprintf("%s failed its pre-launch check.", name)
}

// checkRouted runs the pre-launch check for a launch or swap to m, after the
// key and router checks it depends on. A no-op for native models and when the
// user chose to launch anyway.
func (a *App) checkRouted(m config.Model, skipCheck bool) (warning string, err error) {
	// Ollama on this machine must be running whatever the user chose about
	// the check (ensure, then load the model, then the check itself).
	if err := a.ensureLocal(m); err != nil {
		return "", err
	}
	if err := a.warmLocal(m); err != nil {
		return "", err
	}
	if !m.IsRouted() || skipCheck {
		return "", nil
	}
	if ok, ref := modelReady(m); !ok {
		return "", fmt.Errorf("model %q needs key: set %s in Providers", m.ID, ref)
	}
	if err := a.routerUp(); err != nil {
		return "", err
	}
	return a.preflight(m)
}
