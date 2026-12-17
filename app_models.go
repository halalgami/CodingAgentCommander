package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/halalgami/CodingAgentCommander/internal/anthropic"
	"github.com/halalgami/CodingAgentCommander/internal/bedrock"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/halalgami/CodingAgentCommander/internal/zen"
)

// ModelInfo is the picker entry sent to the frontend.
type ModelInfo struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Routed bool   `json:"routed"`
	Ready  bool   `json:"ready"`
	// Default marks config's default_model. Without it the picker preselected
	// the first catalog entry, so an upgraded config kept preselecting whatever
	// happened to be listed first — never the new models, which merge in at the
	// end.
	Default bool `json:"default"`
	// Provider is the catalog provider id ("anthropic", "ollama-cloud", …).
	// Present so the picker, the card swap and the palette can group by it —
	// they read Config(), not Models(), and ModelDetail's copy is unreachable
	// from there.
	Provider string `json:"provider"`
	// Launchable: false for a model on this machine that hasn't passed the
	// session check (config.Launchable). Pickers hide those rows.
	Launchable bool `json:"launchable"`
}

// refreshAnthropicModels keeps the native side of the catalog current.
//
// Two passes, for two different kinds of staleness. The built-in catalog merges
// synchronously — no network — so the picker is right before the frontend's
// first Config() call, and an install carrying a config written by an older
// build picks up this release's models without hand-editing TOML. Models
// released since the build are found only when the user presses Refresh in the
// Models drawer (RefreshModels → runDiscovery), never at startup.
//
// Add-only in both passes: a model the user renamed or repriced keeps their
// edits, and only ids absent from the catalog are appended. Deletions survive
// too — the built-in pass is gated on anthropic.CatalogRev, so a model removed
// on purpose only comes back after an upgrade that changed the list. Live
// discovery has no such gate: it cannot tell "released since the build" from
// "deleted by the user", and re-adding is the less surprising of the two.
func (a *App) refreshAnthropicModels() {
	a.mu.Lock()
	stale := a.cfg.AnthropicCatalogRev < anthropic.CatalogRev
	a.mu.Unlock()
	if stale {
		if err := a.mergeAnthropic(config.AnthropicModels(), anthropic.CatalogRev); err != nil {
			// Not worth failing launch over — the picker still shows whatever
			// the config already had — but the user has to be told, or a stale
			// picker is indistinguishable from a current one.
			a.reportError(fmt.Sprintf("model catalog could not be updated: %v", err))
		}
	}
}

// anthropicCredential resolves something to authenticate discovery with.
//
// An exported ANTHROPIC_API_KEY wins, matching the SDKs' own precedence and
// letting anyone who wants a specific key force it. Otherwise it falls back to
// the Claude Code OAuth login — the same keychain item the usage drawer reads,
// which is what a subscription-only install actually has. Discovery used to
// require the key and nothing else, which meant it silently never ran for the
// native users it was written for.
func (a *App) anthropicCredential() anthropic.Credential {
	if key := os.Getenv(anthropic.KeyEnv); key != "" {
		return anthropic.Credential{Token: key}
	}
	// Deliberately not cached. The CLI refreshes this token in place, and a
	// cached copy would outlive the refresh and start 401ing; re-reading the
	// keychain once a day costs nothing.
	if tok, err := oauthTokenFn(); err == nil {
		return anthropic.Credential{Token: tok, OAuth: true}
	}
	return anthropic.Credential{}
}

// RefreshModels runs discovery now and reports the outcome to the caller.
// Bound for the models drawer's refresh button, which needs the error in hand
// rather than fired off as a toast.
func (a *App) RefreshModels() error {
	return a.runDiscovery()
}

// runDiscovery merges any models the available credential can see that the
// catalog does not already carry.
//
// Add-only, and the revision is left alone: discovery is not the built-in
// catalog, and stamping CatalogRev here would suppress the next build's merge.
func (a *App) runDiscovery() error {
	// A pass already running is not a failure — the caller gets the result of
	// that one a moment later, via models:updated.
	if !a.discovering.CompareAndSwap(false, true) {
		return nil
	}
	defer a.discovering.Store(false)

	cred := a.anthropicCredential()
	if cred.Empty() {
		return fmt.Errorf("no Anthropic credential: sign in with `claude` once, or export %s", anthropic.KeyEnv)
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	found, err := anthropic.ListModels(ctx, cred)
	if err != nil {
		return fmt.Errorf("could not check Anthropic for new models: %w", err)
	}
	models := make([]config.Model, 0, len(found))
	for _, m := range found {
		models = append(models, config.Model{
			ID: m.ID, Label: m.Label, Provider: config.ProviderAnthropic,
			MaxInputTokens: m.MaxInputTokens, MaxOutputTokens: m.MaxOutputTokens,
		})
	}
	if err := a.mergeAnthropic(models, 0); err != nil {
		return fmt.Errorf("discovered models could not be saved: %w", err)
	}
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "models:updated")
	}
	return nil
}

// mergeAnthropic appends the models whose ids are not already in the catalog and
// persists before committing, matching every other catalog mutation. A rev of 0
// leaves AnthropicCatalogRev alone. Returns nil when there is nothing to do.
//
// Add-only for everything the user can edit — a renamed model keeps its name —
// with one exception: an entry carrying no token limits is backfilled from the
// incoming one. Those limits are new, so a config written by any earlier build
// has none, and add-only alone would mean every pre-existing model banded
// against the fallback window forever. Backfilling only the zero case cannot
// clobber a user's choice, because there was no field to choose.
func (a *App) mergeAnthropic(models []config.Model, rev int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := make(map[string]int, len(a.cfg.Models))
	for i, m := range a.cfg.Models {
		at[m.ID] = i
	}
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	added, filled := 0, 0
	for _, m := range models {
		i, ok := at[m.ID]
		if !ok {
			at[m.ID] = len(next.Models)
			next.Models = append(next.Models, m)
			added++
			continue
		}
		if next.Models[i].MaxInputTokens == 0 && m.MaxInputTokens > 0 {
			next.Models[i].MaxInputTokens = m.MaxInputTokens
			next.Models[i].MaxOutputTokens = m.MaxOutputTokens
			filled++
		}
	}
	if rev > next.AnthropicCatalogRev {
		next.AnthropicCatalogRev = rev
	} else if added == 0 && filled == 0 {
		return nil
	}
	sortAnthropicNewestFirst(next.Models)
	if a.configPath == "" {
		return nil // no config on disk yet (tests)
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next // commit only after successful persist
	return nil
}

// sortAnthropicNewestFirst reorders the anthropic entries newest-first within
// the slots they already occupy, so routed models do not move. Without it every
// merge appends, and a model released after install lands below Haiku.
func sortAnthropicNewestFirst(models []config.Model) {
	var slots []int
	var native []config.Model
	for i, m := range models {
		if m.Provider == config.ProviderAnthropic {
			slots = append(slots, i)
			native = append(native, m)
		}
	}
	sort.SliceStable(native, func(i, j int) bool { return anthropic.Newer(native[i].ID, native[j].ID) })
	for k, i := range slots {
		models[i] = native[k]
	}
}

// snapshotModels returns a copy of the catalog under lock, each model resolved
// against its provider (safe to range lock-free).
func (a *App) snapshotModels() []config.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]config.Model, 0, len(a.cfg.Models))
	for _, m := range a.cfg.Models {
		out = append(out, a.cfg.ResolveModel(m, a.localBase()))
	}
	return out
}

// modelByID looks up a model under lock, resolved against its provider.
func (a *App) modelByID(id string) (config.Model, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m, ok := a.cfg.Model(id)
	if !ok {
		return config.Model{}, false
	}
	return a.cfg.ResolveModel(m, a.localBase()), true
}

// Config returns all models for the picker (native + routed), each flagged
// Routed and Ready (key present for routed; native always ready).
func (a *App) Config() []ModelInfo {
	a.mu.Lock()
	def := a.cfg.DefaultModel
	a.mu.Unlock()
	out := []ModelInfo{}
	// One cache for the whole sweep: this runs on load and after EVERY model or
	// provider mutation in the admin drawer, and each uncached ref is a
	// /usr/bin/security spawn.
	creds := map[string]bool{}
	for _, m := range a.snapshotModels() {
		ready, _ := modelReadyWith(m, creds)
		out = append(out, ModelInfo{
			ID: m.ID, Label: m.Label, Routed: m.IsRouted(), Ready: ready,
			Default: m.ID == def, Provider: m.Provider, Launchable: config.Launchable(m),
		})
	}
	return out
}

// KeyInfo is a provider key slot for the admin panel.
type KeyInfo struct {
	Env      string `json:"env"`
	Set      bool   `json:"set"`
	Optional bool   `json:"optional"`
}

// ProviderInfo describes one definable provider type for the admin panel.
type ProviderInfo struct {
	Type     string `json:"type"`     // "opencode-go" | "bedrock" | "ollama-cloud"
	Defined  bool   `json:"defined"`  // [[providers]] entry exists
	Active   bool   `json:"active"`   // defined && required keys set
	APIBase  string `json:"apiBase"`  // zen or Ollama (default prefilled when undefined)
	Region   string `json:"region"`   // bedrock
	ModelCnt int    `json:"modelCnt"` // catalog models of this type (for remove confirm)
}

// KeyStatus lists credential slots for the DEFINED providers. Slots appear the
// moment a provider is defined — before any of its models exist — which is the
// whole point of the provider-first flow.
func (a *App) KeyStatus() []KeyInfo {
	a.mu.Lock()
	providers := append([]config.Provider{}, a.cfg.Providers...)
	a.mu.Unlock()
	out := []KeyInfo{}
	add := func(ref string, optional bool) {
		v, err := secrets.Get(ref)
		out = append(out, KeyInfo{Env: ref, Set: err == nil && v != "", Optional: optional})
	}
	for _, p := range providers {
		switch p.Type {
		case config.ProviderOpencodeGo:
			add(config.ZenKeyEnv, false)
		case config.ProviderBedrock:
			add(config.AWSAccessKeyEnv, false)
			add(config.AWSSecretKeyEnv, false)
			add(config.AWSSessionTokenEnv, true)
		case config.ProviderOllama:
			add(config.OllamaKeyEnv, false)
		}
	}
	return out
}

// DiscoverBedrockModels lists the text models the stored AWS credentials can
// invoke in region (default us-east-1), for one-click add to the catalog. scope
// picks the cross-region profiles offered: bedrock.ScopeGeo (the default — US
// for a us-* region) or bedrock.ScopeGlobal. Reads the AWS keys from the
// keychain — set them in Providers first.
func (a *App) DiscoverBedrockModels(region, scope string) ([]bedrock.Model, error) {
	ak, _ := secrets.Get(config.AWSAccessKeyEnv)
	sk, _ := secrets.Get(config.AWSSecretKeyEnv)
	token, _ := secrets.Get(config.AWSSessionTokenEnv) // optional
	found, err := bedrock.ListModels(a.ctx, ak, sk, token, region, scope)
	if err != nil {
		return nil, err
	}
	if err := a.mergeBedrockMetadata(found); err != nil {
		a.reportError("Discovered Bedrock limits could not be saved: " + err.Error())
	}
	return found, nil
}

// mergeBedrockMetadata backfills catalog Bedrock rows that match a discovered
// model (same base model id): limits only where none is stored, as
// mergeAnthropic does, and capabilities refreshed, since they are upstream
// facts rather than user edits. Rows that weren't discovered are untouched.
// Persists before committing; nothing to do returns nil.
func (a *App) mergeBedrockMetadata(found []bedrock.Model) error {
	byBase := map[string]bedrock.Model{}
	for _, f := range found {
		byBase[config.BedrockBaseID(f.Upstream)] = f
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	changed := false
	for i, m := range next.Models {
		if m.Provider != config.ProviderBedrock {
			continue
		}
		f, ok := byBase[config.BedrockBaseID(m.Upstream)]
		if !ok {
			continue
		}
		if m.MaxInputTokens == 0 && f.MaxInputTokens > 0 {
			next.Models[i].MaxInputTokens = f.MaxInputTokens
			next.Models[i].MaxOutputTokens = f.MaxOutputTokens
			changed = true
		}
		caps := bedrockCapabilities(f)
		if strings.Join(m.Capabilities, ",") != strings.Join(caps, ",") {
			next.Models[i].Capabilities = caps
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// bedrockCapabilities lists a discovered Bedrock model's capabilities. Every
// discovered model is tool-capable (discovery filters on that).
func bedrockCapabilities(f bedrock.Model) []string {
	if f.Vision {
		return []string{"tools", "vision"}
	}
	return []string{"tools"}
}

// DiscoverZenModels lists the models the stored ZEN_KEY can use on the defined
// OpenCode Zen provider.
func (a *App) DiscoverZenModels() ([]zen.Model, error) {
	a.mu.Lock()
	p, ok := a.cfg.ProviderByType(config.ProviderOpencodeGo)
	a.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("define the OpenCode Zen provider first")
	}
	key, _ := secrets.Get(config.ZenKeyEnv)
	return zen.ListModels(a.ctx, p.APIBase, key)
}

// OllamaModel is one discovered Ollama Cloud model. It carries the catalog ID
// and upstream already computed, so the drawer adds them verbatim rather than
// deriving either — its own derivation mangles dots and colons.
type OllamaModel struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Upstream string `json:"upstream"`
	// From /api/tags and /api/show; zero/empty when Ollama didn't say.
	Capabilities    []string `json:"capabilities"`
	ContextLength   int      `json:"contextLength"`
	ThinkingLevels  []string `json:"thinkingLevels"`
	ThinkingDefault string   `json:"thinkingDefault"`
}

// DiscoverOllamaModels lists the models Ollama Cloud currently serves, and
// checks the stored key while it is there.
//
// The listing itself is anonymous, so it would succeed with no key at all. That
// is why the key check is bolted on here rather than trusted from the listing:
// discovery is the moment the other providers surface a bad key (Zen 401s,
// Bedrock fails signing), and without it Ollama's first sign of a wrong or
// revoked key would be a 401 from the proxy mid-turn, in a session the user has
// already opened.
func (a *App) DiscoverOllamaModels() ([]OllamaModel, error) {
	a.mu.Lock()
	p, ok := a.cfg.ProviderByType(config.ProviderOllama)
	a.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("define the Ollama Cloud provider first")
	}
	base := p.APIBase
	if base == "" {
		base = config.OllamaDefaultAPIBase
	}
	found, err := ollama.ListModels(a.ctx, base)
	if err != nil {
		return nil, err
	}
	// Read the key outside a.mu: secrets.Get hits the keychain and can block on
	// a macOS unlock prompt, and a.mu gates the whole app.
	key, _ := secrets.Get(config.OllamaKeyEnv)
	if err := ollama.VerifyKey(a.ctx, base, key); err != nil {
		return nil, fmt.Errorf("%s was rejected by %s — the model list is public, but launching needs a valid key", config.OllamaKeyEnv, base)
	}
	names := make([]string, 0, len(found))
	for _, m := range found {
		names = append(names, m.ID)
	}
	infos := ollama.ShowAll(a.ctx, base, names)
	if err := a.mergeOllamaMetadata(found, infos); err != nil {
		a.reportError(err.Error())
	}
	out := make([]OllamaModel, 0, len(found))
	for _, m := range found {
		up := config.NormalizeOllamaUpstream(m.ID)
		om := OllamaModel{ID: config.OllamaCatalogID(up), Label: m.Label, Upstream: up, Capabilities: m.Capabilities}
		if info, ok := infos[m.ID]; ok {
			om.ContextLength = info.ContextLength
			om.ThinkingLevels = info.ThinkingLevels
			om.ThinkingDefault = info.ThinkingDefault
			if len(info.Capabilities) > 0 {
				om.Capabilities = info.Capabilities
			}
		}
		out = append(out, om)
	}
	return out, nil
}

// errIncompleteOllamaListing reports a listing that looks partial: empty, or
// missing more than half of the provider's active (not yet retired) catalog
// rows when there are at least minActiveForShrinkCheck of them. Nothing is
// changed, so an Ollama incident can't mark working models retired.
// minActiveForShrinkCheck: below this many active catalog rows, any non-empty
// listing is trusted (a "more than half missing" test is meaningless there).
const minActiveForShrinkCheck = 4

var errIncompleteOllamaListing = errors.New("Ollama returned an incomplete model list; nothing was changed")

// ollamaName is the upstream model name of an Ollama catalog row, with a
// trailing ":latest" removed so "glm-5.3" and "glm-5.3:latest" compare equal.
func ollamaName(upstream string) string {
	n := strings.TrimPrefix(upstream, config.OllamaUpstreamPrefix)
	return strings.TrimSuffix(n, ":latest")
}

// mergeOllamaMetadata applies a successful Ollama Cloud listing (found) and
// the /api/show answers that came back (infos) to the catalog.
func (a *App) mergeOllamaMetadata(found []ollama.Model, infos map[string]ollama.Info) error {
	return a.mergeOllamaRows(config.ProviderOllama, found, infos)
}

// mergeOllamaRows is the merge for any Ollama-compatible provider's rows
// (Ollama Cloud now; Ollama on this Mac in phase D):
//   - listed and shown: fill MaxInputTokens only if 0; refresh capabilities,
//     thinking levels and default; clear Retired.
//   - listed, show failed: clear Retired; nothing else changes.
//   - not listed: Retired, unless the listing looks incomplete, in which case
//     nothing at all changes and errIncompleteOllamaListing is returned.
//
// Persists before committing.
func (a *App) mergeOllamaRows(provider string, found []ollama.Model, infos map[string]ollama.Info) error {
	listedNames := map[string]bool{}
	shown := map[string]ollama.Info{}
	for _, f := range found {
		listedNames[ollamaName(f.ID)] = true
	}
	for name, info := range infos {
		shown[ollamaName(name)] = info
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Completeness is judged on rows not already retired, and only for a
	// catalog big enough for "half missing" to mean an incident: a small
	// catalog whose models really retired must still be flaggable.
	active, missing := 0, 0
	for _, m := range a.cfg.Models {
		if m.Provider != provider || m.Retired {
			continue
		}
		active++
		if !listedNames[ollamaName(m.Upstream)] {
			missing++
		}
	}
	if len(found) == 0 || (active >= minActiveForShrinkCheck && missing*2 > active) {
		return errIncompleteOllamaListing
	}
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	changed := false
	for i, m := range next.Models {
		if m.Provider != provider {
			continue
		}
		name := ollamaName(m.Upstream)
		row := &next.Models[i]
		if !listedNames[name] {
			if !row.Retired {
				row.Retired, changed = true, true
			}
			continue
		}
		if row.Retired {
			row.Retired, changed = false, true
		}
		info, ok := shown[name]
		if !ok {
			continue
		}
		if row.MaxInputTokens == 0 && info.ContextLength > 0 {
			row.MaxInputTokens, changed = info.ContextLength, true
		}
		if strings.Join(row.Capabilities, ",") != strings.Join(info.Capabilities, ",") {
			row.Capabilities, changed = append([]string(nil), info.Capabilities...), true
		}
		if strings.Join(row.ThinkingLevels, ",") != strings.Join(info.ThinkingLevels, ",") || row.ThinkingDefault != info.ThinkingDefault {
			row.ThinkingLevels, row.ThinkingDefault, changed = append([]string(nil), info.ThinkingLevels...), info.ThinkingDefault, true
		}
	}
	if !changed {
		return nil
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// SetKey stores a provider API key in the keychain.
func (a *App) SetKey(env, value string) error { return secrets.Set(env, value) }

// ClearKey removes a provider API key from the keychain.
func (a *App) ClearKey(env string) error { return secrets.Delete(env) }

// ModelInput is the add-model form payload.
type ModelInput struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Upstream string `json:"upstream"`
	APIBase  string `json:"apiBase"`
	KeyEnv   string `json:"keyEnv"`
	Region   string `json:"region"`
	// Optional discovery metadata (zero/empty = unknown).
	MaxInputTokens  int      `json:"maxInputTokens"`
	MaxOutputTokens int      `json:"maxOutputTokens"`
	Capabilities    []string `json:"capabilities"`
	ThinkingLevels  []string `json:"thinkingLevels"`
	ThinkingDefault string   `json:"thinkingDefault"`
}

// ModelDetail is a full catalog row for the admin panel.
type ModelDetail struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Routed   bool   `json:"routed"`
	Upstream string `json:"upstream"`
	APIBase  string `json:"apiBase"`
	KeyEnv   string `json:"keyEnv"`
	Region   string `json:"region"`
	// ContextWindow is the resolved input window (the model's own, or the
	// fallback), so the panel can show what the meter is measuring against.
	ContextWindow   int `json:"contextWindow"`
	MaxOutputTokens int `json:"maxOutputTokens"`
	// AutoContinue is the effective setting; AutoContinueSet says the user
	// chose it (else it is the routed/native default); AutoContinueReady is
	// whether the installed Claude Code can run it at all.
	AutoContinue      bool `json:"autoContinue"`
	AutoContinueSet   bool `json:"autoContinueSet"`
	AutoContinueReady bool `json:"autoContinueReady"`
	// Retired: Ollama didn't list the model at the last complete Discover.
	Retired      bool     `json:"retired"`
	Capabilities []string `json:"capabilities"`
	// Ollama on this machine only.
	LocalRoles   []string `json:"localRoles"`
	LocalChecked bool     `json:"localChecked"`
	LocalFail    string   `json:"localFail"`
	NumCtx       int      `json:"numCtx"`
	LocalSize    int64    `json:"localSize"`
	LocalSource  string   `json:"localSource"`
	Missing      bool     `json:"missing"`
}

// Models returns the full catalog for the admin panel.
func (a *App) Models() []ModelDetail {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []ModelDetail{}
	for _, m := range a.cfg.Models {
		out = append(out, ModelDetail{
			ID: m.ID, Label: m.Label, Provider: m.Provider, Routed: m.IsRouted(),
			Upstream: m.Upstream, APIBase: m.APIBase, KeyEnv: m.KeyEnv, Region: m.Region,
			ContextWindow: m.ContextWindow(), MaxOutputTokens: m.MaxOutputTokens,
			AutoContinue: m.AutoContinueOn(), AutoContinueSet: m.AutoContinue != nil, AutoContinueReady: a.hookHTTP.Load(),
			Retired: m.Retired, Capabilities: m.Capabilities,
			LocalRoles: m.LocalRoles, LocalChecked: m.LocalChecked, LocalFail: m.LocalFail,
			NumCtx: m.NumCtx, LocalSize: m.LocalSize, LocalSource: m.LocalSource, Missing: m.Missing,
		})
	}
	return out
}

// ListProviders reports the definable provider types for the admin panel:
// whether each is defined, active (defined + required keys set), its stored
// endpoint/region, and how many catalog models use it (for remove confirm).
func (a *App) ListProviders() []ProviderInfo {
	a.mu.Lock()
	byType := map[string]config.Provider{}
	for _, p := range a.cfg.Providers {
		byType[p.Type] = p
	}
	modelCnt := map[string]int{}
	for _, m := range a.cfg.Models {
		modelCnt[m.Provider]++
	}
	a.mu.Unlock()

	// secrets.Get hits the keychain and can block on a macOS unlock prompt;
	// do it lock-free so it can't freeze the whole app (a.mu gates everything).
	keySet := func(ref string) bool { v, err := secrets.Get(ref); return err == nil && v != "" }
	out := []ProviderInfo{}
	for _, t := range config.DefinableProviderTypes {
		p, defined := byType[t]
		info := ProviderInfo{Type: t, Defined: defined, APIBase: p.APIBase, Region: p.Region, ModelCnt: modelCnt[t]}
		if !defined {
			switch t {
			case config.ProviderOpencodeGo:
				info.APIBase = config.ZenDefaultAPIBase
			case config.ProviderOllama:
				info.APIBase = config.OllamaDefaultAPIBase
			}
		}
		switch t {
		case config.ProviderOpencodeGo:
			info.Active = defined && keySet(config.ZenKeyEnv)
		case config.ProviderBedrock:
			info.Active = defined && keySet(config.AWSAccessKeyEnv) && keySet(config.AWSSecretKeyEnv)
		case config.ProviderOllama:
			// Key PRESENCE only: Ollama's listing endpoint is anonymous, so
			// nothing here has ever exercised the key. The drawer says "key
			// stored" rather than "active" for this provider so the difference
			// is not hidden.
			info.Active = defined && keySet(config.OllamaKeyEnv)
		case config.ProviderOllamaLocal:
			// No key: defined is all it takes. Whether a runtime answers is
			// shown separately (LocalOllamaState).
			info.Active = defined
		}
		out = append(out, info)
	}
	return out
}

// AddProvider defines a new provider entry, persisting before it is committed
// to the in-memory catalog.
func (a *App) AddProvider(ptype, apiBase, region string) error {
	ptype = strings.TrimSpace(ptype)
	if !slices.Contains(config.DefinableProviderTypes, ptype) {
		return fmt.Errorf("unknown provider type %q", ptype)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.cfg.ProviderByType(ptype); ok {
		return fmt.Errorf("provider %q already defined", ptype)
	}
	p := config.Provider{Type: ptype}
	switch ptype {
	case config.ProviderOpencodeGo:
		p.APIBase = strings.TrimSpace(apiBase)
		if p.APIBase == "" {
			p.APIBase = config.ZenDefaultAPIBase
		}
	case config.ProviderBedrock:
		p.Region = strings.TrimSpace(region)
		if p.Region == "" {
			p.Region = "us-east-1"
		}
	case config.ProviderOllama:
		p.APIBase = strings.TrimSpace(apiBase)
		if p.APIBase == "" {
			p.APIBase = config.OllamaDefaultAPIBase
		}
	}
	next := a.cfg
	next.Providers = append(append([]config.Provider{}, a.cfg.Providers...), p)
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// RemoveProvider drops a provider entry and its models, persisting before it
// is committed to the in-memory catalog. Refuses if one of its models is the
// default model.
func (a *App) RemoveProvider(ptype string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.cfg.ProviderByType(ptype); !ok {
		return fmt.Errorf("provider %q not defined", ptype)
	}
	for _, m := range a.cfg.Models {
		if m.Provider == ptype && m.ID == a.cfg.DefaultModel {
			return fmt.Errorf("cannot remove %s: its model %q is the default model", ptype, m.ID)
		}
	}
	next := a.cfg
	next.Providers = nil
	for _, p := range a.cfg.Providers {
		if p.Type != ptype {
			next.Providers = append(next.Providers, p)
		}
	}
	next.Models = nil
	for _, m := range a.cfg.Models {
		if m.Provider != ptype {
			next.Models = append(next.Models, m)
		}
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// providerDefined reports whether ptype has a [[providers]] entry. Caller must
// hold a.mu.
func (a *App) providerDefined(ptype string) (config.Provider, bool) {
	return a.cfg.ProviderByType(ptype)
}

// AddModel validates and appends a catalog model, persisting before it is
// committed to the in-memory catalog.
func (a *App) AddModel(in ModelInput) error {
	in.ID = strings.TrimSpace(in.ID)
	in.Provider = strings.TrimSpace(in.Provider)
	if in.ID == "" || in.Provider == "" {
		return fmt.Errorf("id and provider are required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch in.Provider {
	case config.ProviderAnthropic:
		in.Upstream, in.APIBase, in.KeyEnv, in.Region = "", "", "", "" // native carries no routed fields
	case config.ProviderBedrock:
		// Credentials come from the shared AWS_* keychain refs (set in Providers),
		// so no key_env/api_base — only the bedrock/ model string; region is
		// per-model (from discovery/form) and defaults from the provider entry
		// at resolution time if left empty.
		if _, ok := a.providerDefined(config.ProviderBedrock); !ok {
			return fmt.Errorf("define the Bedrock provider in Providers first")
		}
		in.Upstream = strings.TrimSpace(in.Upstream)
		if in.Upstream == "" {
			return fmt.Errorf("bedrock models require upstream (bedrock/<model-id>)")
		}
		in.Upstream = config.NormalizeBedrockUpstream(in.Upstream)
		in.APIBase, in.KeyEnv = "", "" // region kept: per-model, from discovery or form
	case config.ProviderOpencodeGo:
		if _, ok := a.providerDefined(config.ProviderOpencodeGo); !ok {
			return fmt.Errorf("define the OpenCode Zen provider in Providers first")
		}
		if in.Upstream == "" {
			return fmt.Errorf("routed models require upstream")
		}
		in.APIBase, in.KeyEnv, in.Region = "", "", "" // provider supplies these
	case config.ProviderOllama:
		if _, ok := a.providerDefined(config.ProviderOllama); !ok {
			return fmt.Errorf("define the Ollama Cloud provider in Providers first")
		}
		in.Upstream = strings.TrimSpace(in.Upstream)
		if in.Upstream == "" {
			return fmt.Errorf("ollama models require upstream (the model name, e.g. glm-5.3)")
		}
		in.Upstream = config.NormalizeOllamaUpstream(in.Upstream)
		// The ID is DERIVED, never taken from the form: the drawer's manual-add
		// path mangles dots and colons, so the same model added two ways would
		// otherwise land as two catalog rows pointing at one upstream.
		in.ID = config.OllamaCatalogID(in.Upstream)
		in.APIBase, in.KeyEnv, in.Region = "", "", "" // provider supplies these
	default:
		return fmt.Errorf("unknown provider %q", in.Provider)
	}
	if _, ok := a.cfg.Model(in.ID); ok {
		return fmt.Errorf("model %q already exists", in.ID)
	}
	next := a.cfg
	next.Models = append(append([]config.Model{}, a.cfg.Models...), config.Model{
		ID: in.ID, Label: in.Label, Provider: in.Provider,
		Upstream: in.Upstream, APIBase: in.APIBase, KeyEnv: in.KeyEnv, Region: in.Region,
		// Limits and capabilities come from discovery when it has them; a
		// hand-added model has none, and ContextWindow() supplies the fallback.
		MaxInputTokens: in.MaxInputTokens, MaxOutputTokens: in.MaxOutputTokens,
		Capabilities: in.Capabilities, ThinkingLevels: in.ThinkingLevels, ThinkingDefault: in.ThinkingDefault,
	})
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next // commit only after successful persist
	return nil
}

// RemoveModel drops a model (never the default), persisting before it is
// committed to the in-memory catalog.
func (a *App) RemoveModel(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id == a.cfg.DefaultModel {
		return fmt.Errorf("cannot remove the default model")
	}
	kept := make([]config.Model, 0, len(a.cfg.Models))
	found := false
	for _, m := range a.cfg.Models {
		if m.ID == id {
			found = true
			continue
		}
		kept = append(kept, m)
	}
	if !found {
		return fmt.Errorf("model %q not found", id)
	}
	next := a.cfg
	next.Models = kept
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}
