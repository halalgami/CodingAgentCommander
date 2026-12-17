package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/capability"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
)

// warmBudget bounds loading a model into memory before a session starts.
const warmBudget = 120 * time.Second

// ensureLocal makes sure Ollama on this machine is running before a local
// model is used. The user's own Ollama starts only when they said not to ask
// (Settings, or "Don't ask again"); otherwise the caller gets the typed error
// "local-needs-start:<app|cli>" and the frontend asks.
func (a *App) ensureLocal(m config.Model) error {
	if m.Provider != config.ProviderOllamaLocal {
		return nil
	}
	a.mu.Lock()
	allow := a.cfg.Local.StartWithoutAsking
	a.mu.Unlock()
	rt := a.localRT()
	_, err := rt.Ensure(a.bg(), allow)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, localollama.ErrNeedsStart):
		return fmt.Errorf("local-needs-start:%s", rt.Cached().UserInstalled)
	case errors.Is(err, localollama.ErrNotInstalled):
		return errors.New("Ollama isn't installed on this Mac; install it in Providers → Ollama · this Mac")
	case errors.Is(err, localollama.ErrTooOld):
		st := rt.Cached()
		return fmt.Errorf("your Ollama %s is older than %s; update it", st.Version, st.MinVersion)
	case errors.Is(err, localollama.ErrNonLoopback):
		return errors.New("your Ollama listens only on a network address; set OLLAMA_HOST=127.0.0.1 to use it here")
	}
	return err
}

// StartLocalOllama starts the user's own Ollama (the answer to the ask), and
// with remember stops asking from now on.
func (a *App) StartLocalOllama(remember bool) error {
	// Ensure with permission starts whichever Ollama is here: the user's own,
	// or Commander's managed copy.
	base, err := a.localRT().Ensure(a.bg(), true)
	if err != nil {
		a.localLog("start Ollama: FAILED: %s", err)
		return err
	}
	a.localLog("start Ollama: running at %s", base)
	// "Don't ask again" only once it really started: a failed start must
	// not silence the question next time.
	if remember {
		return a.SetLocalSettings(LocalSettingsView{StartWithoutAsking: true})
	}
	return nil
}

// LocalSettingsView is Settings → Models' local section.
type LocalSettingsView struct {
	StartWithoutAsking bool `json:"startWithoutAsking"`
}

// LocalSettings reports the local settings.
func (a *App) LocalSettings() LocalSettingsView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return LocalSettingsView{StartWithoutAsking: a.cfg.Local.StartWithoutAsking}
}

// SetLocalSettings saves the local settings.
func (a *App) SetLocalSettings(v LocalSettingsView) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.Local.StartWithoutAsking = v.StartWithoutAsking
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// warmLocal loads a local model at its installed context before the session
// starts, so the first reply isn't a cold load (and isn't loaded twice: the
// num_ctx matches the yaml's). Ollama's answer is read: a model that's gone
// or doesn't fit in memory stops the launch with the reason; a load slower
// than the budget lets the launch go on with a toast.
func (a *App) warmLocal(m config.Model) error {
	if m.Provider != config.ProviderOllamaLocal {
		return nil
	}
	base := a.localBase()
	if base == "" {
		return nil
	}
	label := m.Label
	if label == "" {
		label = m.ID
	}
	a.emitLocal("local:loading", label)
	defer a.emitLocal("local:loaded", label)
	body, _ := json.Marshal(map[string]any{
		"model":      strings.TrimPrefix(m.Upstream, config.OllamaUpstreamPrefix),
		"keep_alive": "15m",
		"options":    map[string]any{"num_ctx": m.NumCtx},
	})
	ctx, cancel := context.WithTimeout(a.bg(), warmBudget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := defaultLongClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			a.reportError(fmt.Sprintf("%s is still loading into memory; its first reply may be slow", label))
			return nil
		}
		return fmt.Errorf("Ollama on this Mac stopped answering while loading %s", label)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
	switch {
	case resp.StatusCode == http.StatusNotFound:
		// Mark it, so Manage shows Reinstall as this message says.
		_ = a.updateLocalRow(m.ID, func(r *config.Model) { r.Missing = true })
		return fmt.Errorf("%s is no longer on this Mac; Reinstall it in Capabilities → Models on this Mac", label)
	case strings.Contains(strings.ToLower(e.Error), "memory"):
		return fmt.Errorf("%s doesn't fit in memory right now (%s); close other models or pick a smaller context", label, e.Error)
	case e.Error != "":
		return fmt.Errorf("Ollama couldn't load %s: %s", label, e.Error)
	}
	return fmt.Errorf("Ollama couldn't load %s: %s", label, resp.Status)
}

// warmProfileHelper warms the session profile's local image helper too, in
// the background, so the first image isn't a cold load either.
func (a *App) warmProfileHelper(m config.Model, profileID string) {
	cfg := a.cfgSnapshot()
	e := profile.Effect(profile.Resolve(cfg, profileID), m, cfg.Models)
	if e.Helper == nil || e.Helper.Provider != config.ProviderOllamaLocal {
		return
	}
	h := *e.Helper
	go func() {
		if a.ensureLocal(h) == nil {
			if err := a.warmLocal(h); err != nil {
				a.reportError("Image helper: " + err.Error())
			}
		}
	}()
}

// localNotice is a temporary helper failure the user can fix now.
type localNotice struct{ msg string }

func (e localNotice) Error() string         { return e.msg }
func (e localNotice) NoticeMessage() string { return e.msg }

func asNotice(err error, target *interface{ NoticeMessage() string }) bool {
	return errors.As(err, target)
}

// localAwareDescriber starts (or asks about) Ollama before a local helper is
// used. A helper never asks mid-request: with asking on and Ollama stopped,
// the image falls back with a notice that says why.
type localAwareDescriber struct {
	inner capability.Describer
	a     *App
}

func (d localAwareDescriber) Describe(ctx context.Context, helper config.Model, mediaType, data string) (string, error) {
	if helper.Provider == config.ProviderOllamaLocal {
		if err := d.a.ensureLocal(helper); err != nil {
			if strings.HasPrefix(err.Error(), "local-needs-start:") {
				return "", localNotice{"Ollama isn't running; start it from Providers to use the local helper."}
			}
			return "", localNotice{err.Error()}
		}
	}
	return d.inner.Describe(ctx, helper, mediaType, data)
}
