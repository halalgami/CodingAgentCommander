package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/deps"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
)

// routerConfigAndEnv builds the LiteLLM config for the catalog's routed models
// and resolves each model's key_env from the keychain. Returns the yaml, the
// KEY_ENV=value env entries for the proxy process, and the list of key_envs
// that have no stored key (missing).
func (a *App) routerConfigAndEnv() ([]byte, []string, []string, error) {
	models := a.snapshotModels()
	seen := map[string]bool{}
	keyOK := map[string]bool{}
	var env, missing []string
	// inject resolves ref from the keychain (once) into the proxy env; returns
	// whether the key is present. Safe to call repeatedly for the same ref.
	inject := func(ref string) bool {
		if !seen[ref] {
			seen[ref] = true
			if val, gerr := secrets.Get(ref); gerr == nil && val != "" {
				keyOK[ref] = true
				env = append(env, router.ProxyEnvName(ref)+"="+val)
			}
		}
		return keyOK[ref]
	}
	for _, m := range models {
		if !m.IsRouted() {
			continue
		}
		for _, ref := range m.CredEnvs() { // required
			if !inject(ref) && !contains(missing, ref) {
				missing = append(missing, ref)
			}
		}
		for _, ref := range m.OptionalCredEnvs() { // best-effort, never "missing"
			inject(ref)
		}
	}
	var ready []config.Model
	for _, m := range models {
		if m.IsRouted() && credsPresent(m, keyOK) {
			ready = append(ready, m)
		}
	}
	opts := router.Options{AWSSessionToken: keyOK[config.AWSSessionTokenEnv]}
	env = append(env, router.ModelInfoEnv(ready)...)
	if skip := router.ThinkingSkipIDs(ready); len(skip) > 0 {
		env = append(env, router.SkipThinkingEnv+"="+strings.Join(skip, ","))
	}
	if tools := router.ToolModelIDs(ready); len(tools) > 0 {
		env = append(env, router.ToolModelsEnv+"="+strings.Join(tools, ","))
	}
	if em := router.EffortMap(ready); len(em) > 0 {
		b, err := json.Marshal(em)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("encode effort map: %w", err)
		}
		env = append(env, router.EffortMapEnv+"="+string(b))
	}
	a.caps.mu.Lock()
	capToken := a.caps.token
	a.caps.mu.Unlock()
	if a.wsPort != 0 && capToken != "" {
		opts.CapabilityURL = "http://127.0.0.1:" + strconv.Itoa(a.wsPort)
		opts.CapabilityToken = capToken
		media, err := json.Marshal(router.NativeMedia(ready))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("encode native media: %w", err)
		}
		env = append(env,
			router.CapabilityURLEnv+"="+opts.CapabilityURL,
			router.CapabilityTokenEnv+"="+capToken,
			router.SessionsFileEnv+"="+a.capSessionsPath(),
			router.NativeMediaEnv+"="+string(media))
	}
	yaml, err := router.GenerateConfig(ready, a.masterKey, opts)
	if err != nil {
		return nil, nil, nil, err
	}
	return yaml, env, missing, nil
}

// credsPresent reports whether every keychain ref the model needs is in have.
func credsPresent(m config.Model, have map[string]bool) bool {
	for _, ref := range m.CredEnvs() {
		if !have[ref] {
			return false
		}
	}
	return true
}

// credOK reports whether one keychain ref is set, memoizing into cache.
//
// go-keyring's darwin backend SPAWNS /usr/bin/security for every read (~10ms).
// Models share refs heavily — a dozen Zen models all name ZEN_KEY — so without
// a cache a single sweep pays that per model rather than per credential, and on
// a locked keychain each spawn can prompt.
func credOK(ref string, cache map[string]bool) bool {
	if v, ok := cache[ref]; ok {
		return v
	}
	v, err := secrets.Get(ref)
	ok := err == nil && v != ""
	cache[ref] = ok
	return ok
}

// modelReadyWith is modelReady over a shared lookup cache, for callers checking
// many models at once. The cache is per-sweep, never long-lived: a stale answer
// here would claim a model is ready after its key was deleted.
func modelReadyWith(m config.Model, cache map[string]bool) (bool, string) {
	for _, ref := range m.CredEnvs() {
		if !credOK(ref, cache) {
			return false, ref
		}
	}
	return true, ""
}

// modelReady reports whether every credential the model needs is in the
// keychain; on the first missing one it returns that ref for the error message.
func modelReady(m config.Model) (bool, string) {
	return modelReadyWith(m, map[string]bool{})
}

// LitellmRuntimeStatus reports whether the LiteLLM proxy runtime is resolvable
// (system pip install or the app-managed venv) and, if not, whether a first-run
// install can build it here. The frontend calls this to decide whether to prompt.
func (a *App) LitellmRuntimeStatus() router.RuntimeStatus { return router.Status() }

// InstallLitellmRuntime builds the managed LiteLLM runtime in the background,
// streaming progress to the frontend via events:
//
//	litellm-install:log    string  — one line of venv/pip output
//	litellm-install:done   (none)  — install succeeded
//	litellm-install:error  string  — install failed, with the message
//
// It returns immediately; the frontend listens for the terminal event. A second
// call while an install is in flight is a no-op.
func (a *App) InstallLitellmRuntime() {
	if !a.runtimeInstalling.CompareAndSwap(false, true) {
		return // an install is already running
	}
	go func() {
		defer a.runtimeInstalling.Store(false)
		emit := func(line string) { wruntime.EventsEmit(a.ctx, "litellm-install:log", line) }
		if err := router.InstallRuntime(a.ctx, "", emit); err != nil {
			wruntime.EventsEmit(a.ctx, "litellm-install:error", err.Error())
			return
		}
		wruntime.EventsEmit(a.ctx, "litellm-install:done")
	}()
}

// DependencyStatus reports every external tool Commander needs — tmux (psmux on
// Windows), pwsh 7 there too, and the claude CLI — with the resolved path and an
// install hint for the ones that are missing.
//
// The frontend calls this on startup so a missing dependency surfaces as a named
// prompt rather than as `exec: "tmux": executable file not found in %PATH%` on
// the first launch attempt.
func (a *App) DependencyStatus() []deps.Tool { return deps.Status() }

// InstallPwsh downloads the pinned PowerShell 7 into the managed runtime dir in
// the background, streaming progress to the frontend via events:
//
//	pwsh-install:log    string  — one line of download/extract progress
//	pwsh-install:done   (none)  — install succeeded
//	pwsh-install:error  string  — install failed, with the message
//
// It returns immediately; the frontend listens for the terminal event. A second
// call while an install is in flight is a no-op. Windows-only in practice — off
// Windows deps.InstallPwsh reports that pwsh is not required.
func (a *App) InstallPwsh() {
	if !a.pwshInstalling.CompareAndSwap(false, true) {
		return // an install is already running
	}
	go func() {
		defer a.pwshInstalling.Store(false)
		emit := func(line string) { wruntime.EventsEmit(a.ctx, "pwsh-install:log", line) }
		if err := deps.InstallPwsh(a.ctx, emit); err != nil {
			wruntime.EventsEmit(a.ctx, "pwsh-install:error", err.Error())
			return
		}
		wruntime.EventsEmit(a.ctx, "pwsh-install:done")
	}()
}

// litellmConfigPath is where the generated LiteLLM config.yaml is written.
func (a *App) litellmConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "litellm.yaml")
}

// ensureRouter starts the LiteLLM proxy, injecting provider keys, and errors
// (without starting anything) if a required key is missing. If the proxy is
// already running but the resolved config has since drifted — a routed model or
// its key was added after start — it restarts on the same port so the new model
// list takes effect (otherwise that model would 404).
func (a *App) ensureRouter() error {
	a.routerMu.Lock()
	defer a.routerMu.Unlock()
	yaml, env, _, err := a.routerConfigAndEnv()
	if err != nil {
		return err
	}
	h := hashConfig(yaml, env)
	if a.router.Running() {
		if h == a.routerHash {
			return nil // already serving exactly this config
		}
		_ = a.router.Stop() // config drifted; restart with the new model list
	}
	p := a.litellmConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, yaml, 0o600); err != nil {
		return err
	}
	// The generated config references the strip_thinking callback; write the
	// module next to the yaml so litellm (run from this dir) can import it.
	hookPath := filepath.Join(filepath.Dir(p), router.HookFile)
	if err := os.WriteFile(hookPath, router.HookSource(), 0o644); err != nil {
		return err
	}
	a.router.ConfigPath = p
	a.router.Env = env
	// Kept across restarts (only the next Start truncates it) so a failed boot
	// can be read after the fact; the GUI has no stderr of its own to show.
	a.router.LogPath = filepath.Join(filepath.Dir(p), "litellm.log")
	if err := a.router.Start(); err != nil {
		a.dropReusedIdentity(true) // litellm never launched: no bind happened
		return err
	}
	// 60s wall-clock, matching delegate.StartProxy. A healthy start measures
	// ~12s on Windows with 17 Ollama models.
	ctx := a.ctx
	if ctx == nil { // tests drive ensureRouter without Wails' startup
		ctx = context.Background()
	}
	if err := a.router.WaitHealthy(ctx, 60*time.Second); err != nil {
		_ = a.router.Stop() // reset so a later launch can retry
		a.routerHash = ""
		a.dropReusedIdentity(false)
		return fmt.Errorf("LiteLLM did not become healthy: %w", err)
	}
	a.routerHash = h
	a.saveProxyPort(a.router.Port)
	return nil
}

// hashConfig fingerprints the generated yaml plus the (order-independent) env so
// ensureRouter can tell whether the running proxy is serving the current config.
func hashConfig(yaml []byte, env []string) string {
	sorted := append([]string(nil), env...)
	sort.Strings(sorted)
	h := sha256.New()
	h.Write(yaml)
	for _, e := range sorted {
		h.Write([]byte{0})
		h.Write([]byte(e))
	}
	return hex.EncodeToString(h.Sum(nil))
}
