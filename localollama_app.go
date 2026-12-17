package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
	"github.com/halalgami/CodingAgentCommander/internal/ollama"
	"github.com/halalgami/CodingAgentCommander/internal/router"
)

// localCtl is the App's state for Ollama on this machine.
type localCtl struct {
	mu            sync.Mutex
	rt            *localollama.Runtime
	src           localollama.Sources
	srcSet        bool
	cache         map[string]candEntry
	installing    atomic.Bool // the runtime install
	modelBusy     atomic.Bool // a model install
	cancelRuntime context.CancelFunc
	cancelModel   context.CancelFunc
	budgetOnce    sync.Once
	budgetVal     int64
	// Seams for tests; nil means the real thing.
	budget       func() int64
	diskFree     func(string) int64
	litellmReady func() bool
	afterInstall func(id string) // optional hook after a pull
	// The running check (one at a time): its cancel and its scratch proxy's
	// stop, so Cancel and quit can end both.
	qualifyBusy   atomic.Bool
	cancelQualify context.CancelFunc
	stopScratch   func()
	last          LocalResultView // the last install, check or remove
	installingID  string          // the model a running install or update is for
	checkingID    string          // the model a running check is for
	scratch       func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error)
}

type candEntry struct {
	c       localollama.Candidate
	arch    *ollama.Arch
	archErr error
	at      time.Time
}

const (
	candTTL      = 30 * time.Minute
	candCacheMax = 64
)

// localRT is the runtime, made on first use.
func (a *App) localRT() *localollama.Runtime {
	a.lo.mu.Lock()
	defer a.lo.mu.Unlock()
	if a.lo.rt == nil {
		a.lo.rt = localollama.New(localollama.DefaultDeps(a.stateDir()))
	}
	return a.lo.rt
}

func (a *App) localSources() localollama.Sources {
	a.lo.mu.Lock()
	defer a.lo.mu.Unlock()
	if a.lo.src.HTTP == nil {
		a.lo.src = localollama.DefaultSources()
	}
	return a.lo.src
}

func (a *App) localBudget() int64 {
	if a.lo.budget != nil {
		return a.lo.budget()
	}
	// The GPU's working-set size doesn't change while Commander runs; asking
	// Metal on every fit check and profile summary was wasted work.
	a.lo.budgetOnce.Do(func() { a.lo.budgetVal = localollama.Budget() })
	return a.lo.budgetVal
}

// localModelsDir is where the user's Ollama keeps models: OLLAMA_MODELS from
// the GUI session's env, else Ollama's default.
func (a *App) localModelsDir() string {
	if d := a.localRT().Getenv("OLLAMA_MODELS"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ollama", "models")
}

func (a *App) localDiskFree() int64 {
	if a.lo.diskFree != nil {
		return a.lo.diskFree(a.localModelsDir())
	}
	return localollama.DiskFree(a.localModelsDir())
}

func (a *App) litellmInstalled() bool {
	if a.lo.litellmReady != nil {
		return a.lo.litellmReady()
	}
	return router.Status().Installed
}

func (a *App) emitLocal(event string, data ...any) {
	if a.emitter != nil {
		a.emitter.Emit(event, data...)
	}
}

func (a *App) bg() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// LocalOllamaState reports the local runtime (probing loopback only).
func (a *App) LocalOllamaState() localollama.State {
	rt := a.localRT()
	if st := rt.Cached(); st.Platform != "" {
		return st
	}
	return rt.State(a.bg())
}

// RefreshLocalOllamaState probes loopback again.
func (a *App) RefreshLocalOllamaState() localollama.State { return a.localRT().State(a.bg()) }

// InstallLocalOllama downloads and installs the pinned runtime. Events:
// local-ollama-install:progress (Progress), :log (string), :done, :error.
func (a *App) InstallLocalOllama() {
	if !a.lo.installing.CompareAndSwap(false, true) {
		a.emitLocal("local-ollama-install:error", "an install is already running")
		return
	}
	ctx, cancel := context.WithCancel(a.bg())
	a.lo.mu.Lock()
	a.lo.cancelRuntime = cancel
	a.lo.mu.Unlock()
	go func() {
		defer a.lo.installing.Store(false)
		defer cancel()
		var last time.Time
		err := a.localRT().Install(ctx, func(p localollama.Progress) {
			if p.Line != "" {
				a.emitLocal("local-ollama-install:log", p.Line)
			}
			if time.Since(last) >= 250*time.Millisecond || p.Phase == "done" {
				last = time.Now()
				a.emitLocal("local-ollama-install:progress", p)
			}
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				err = errors.New("cancelled")
			}
			a.emitLocal("local-ollama-install:error", err.Error())
			return
		}
		a.localRT().State(a.bg())
		a.emitLocal("local-ollama-install:done")
	}()
}

// CancelLocalOllamaInstall stops a running runtime install.
func (a *App) CancelLocalOllamaInstall() {
	a.lo.mu.Lock()
	c := a.lo.cancelRuntime
	a.lo.mu.Unlock()
	if c != nil {
		c()
	}
}

// CandidateView is one installable model for the Add local model modal.
type CandidateView struct {
	Token     string `json:"token"`
	Name      string `json:"name"`
	Source    string `json:"source"`
	Size      int64  `json:"size"`
	License   string `json:"license"`
	Downloads int    `json:"downloads"`
	Updated   int64  `json:"updated"` // unix seconds, 0 unknown
	Gated     bool   `json:"gated"`
	Vision    bool   `json:"vision"`
	Split     bool   `json:"split"`
	Installed bool   `json:"installed"`
	Role      string `json:"role"` // Recommended only
	Why       string `json:"why"`
}

func newToken() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *App) remember(c localollama.Candidate) string {
	a.lo.mu.Lock()
	defer a.lo.mu.Unlock()
	if a.lo.cache == nil {
		a.lo.cache = map[string]candEntry{}
	}
	now := time.Now()
	for k, e := range a.lo.cache {
		if now.Sub(e.at) > candTTL {
			delete(a.lo.cache, k)
		}
	}
	for len(a.lo.cache) >= candCacheMax {
		var oldest string
		for k, e := range a.lo.cache {
			if oldest == "" || e.at.Before(a.lo.cache[oldest].at) {
				oldest = k
			}
		}
		delete(a.lo.cache, oldest)
	}
	tok := newToken()
	a.lo.cache[tok] = candEntry{c: c, at: now}
	return tok
}

// entryName is the candidate name behind a token ("" if unknown).
func (a *App) entryName(tok string) string {
	e, err := a.entry(tok)
	if err != nil {
		return ""
	}
	return e.c.Name
}

func (a *App) entry(tok string) (candEntry, error) {
	a.lo.mu.Lock()
	defer a.lo.mu.Unlock()
	e, ok := a.lo.cache[tok]
	if !ok || time.Since(e.at) > candTTL {
		return candEntry{}, errors.New("this list has expired; search again")
	}
	return e, nil
}

func (a *App) view(c localollama.Candidate, role, why string) CandidateView {
	v := CandidateView{Token: a.remember(c), Name: c.Name, Source: c.Source, Size: c.Size(), License: c.License,
		Downloads: c.Downloads, Gated: c.Gated, Vision: c.Vision, Split: c.Split, Role: role, Why: why}
	if !c.Updated.IsZero() {
		v.Updated = c.Updated.Unix()
	}
	if m, ok := a.cfgSnapshot().Model(config.LocalCatalogID(c.Name)); ok && !m.Missing {
		v.Installed = true
	}
	return v
}

// LocalCandidates lists installable models. source: "recommended", "library"
// (query = exact name) or "hf" (query = search text, owner/name or a URL; a
// repo lists its quantisations). Network only on this call (a user action).
func (a *App) LocalCandidates(source, query string) ([]CandidateView, error) {
	src := a.localSources()
	ctx := a.bg()
	out := []CandidateView{}
	switch source {
	case "recommended":
		st := a.LocalOllamaState()
		for _, r := range localollama.Recommended(a.localBudget(), st.Platform) {
			if c, err := src.LibraryCandidate(ctx, r.Name); err == nil {
				out = append(out, a.view(c, r.Role, r.Why))
			}
		}
	case "library":
		c, err := src.LibraryCandidate(ctx, query)
		if errors.Is(err, localollama.ErrNotFound) {
			return nil, fmt.Errorf("Ollama's library has no model called %q", query)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a.view(c, "", ""))
	case "hf":
		cs, err := src.HFCandidates(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			out = append(out, a.view(c, "", ""))
		}
	case "hf-search":
		repos, err := src.HFSearch(ctx, query, 20)
		if err != nil {
			return nil, err
		}
		for _, r := range repos {
			v := CandidateView{Name: r.ID, Source: "hf-repo", Downloads: r.Downloads, Gated: r.Gated}
			if !r.Updated.IsZero() {
				v.Updated = r.Updated.Unix()
			}
			out = append(out, v)
		}
	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
	return out, nil
}

// FitView is the fit check for one candidate at one context.
type FitView struct {
	localollama.Fit
	Token          string `json:"token"`
	Ctx            int    `json:"ctx"`
	DefaultSession int    `json:"defaultSession"`
	DefaultHelper  int    `json:"defaultHelper"`
	Size           int64  `json:"size"`
	Vision         bool   `json:"vision"`
	ArchError      string `json:"archError"`
}

// pinned resolves a token to its pinned candidate and architecture, fetching
// both once and keeping them with the token.
func (a *App) pinned(tok string) (candEntry, error) {
	e, err := a.entry(tok)
	if err != nil {
		return e, err
	}
	if e.c.Pinned && (e.arch != nil || e.archErr != nil) {
		return e, nil
	}
	src := a.localSources()
	if !e.c.Pinned {
		c, err := src.Pin(a.bg(), e.c)
		if err != nil {
			return e, fmt.Errorf("read %s's manifest: %w", e.c.Name, err)
		}
		e.c = c
	}
	if u := e.c.ModelURL(); u != "" && e.arch == nil && e.archErr == nil {
		e.arch, e.archErr = src.ReadGGUFHeader(a.bg(), u)
		if e.archErr == nil && e.arch == nil {
			e.archErr = errors.New("no architecture numbers")
		}
	}
	a.lo.mu.Lock()
	if cur, ok := a.lo.cache[tok]; ok {
		e.at = cur.at
		a.lo.cache[tok] = e
	}
	a.lo.mu.Unlock()
	return e, nil
}

// LocalFit checks memory and disk for a candidate at a context size.
func (a *App) LocalFit(tok string, ctxTokens int) (FitView, error) {
	e, err := a.pinned(tok)
	if err != nil {
		return FitView{}, err
	}
	st := a.LocalOllamaState()
	f := localollama.Estimate(e.c, e.arch, a.localBudget(), a.localDiskFree(), st.Platform, ctxTokens)
	v := FitView{Fit: f, Token: tok, Ctx: ctxTokens, DefaultSession: localollama.DefaultContext(f, true),
		DefaultHelper: localollama.DefaultContext(f, false), Size: e.c.Size(), Vision: e.c.Vision}
	if e.archErr != nil {
		v.ArchError = e.archErr.Error()
	}
	return v, nil
}

// InstallLocalModel pulls a candidate into the local Ollama at a context
// size. Events: local-model:progress (PullProgress), :done (catalog id),
// :error (message, or "needs-litellm"). Never restarts the shared proxy.
func (a *App) InstallLocalModel(tok string, ctxTokens int) { a.startInstall(tok, ctxTokens, false) }

// UpdateLocalModel re-pulls an installed model (Manage's Update, Download
// again and Reinstall) and then checks it again in Go, since no window waits
// for it. Its own events keep it apart from an add-window install:
// local-model:progress, then :updated or :update-error, then :checked.
func (a *App) UpdateLocalModel(tok string, ctxTokens int) { a.startInstall(tok, ctxTokens, true) }

func (a *App) startInstall(tok string, ctxTokens int, update bool) {
	name := a.entryName(tok)
	label := name
	if label == "" {
		label = "(unknown model)"
	}
	kind, doneEv, errEv := "install", "local-model:done", "local-model:error"
	if update {
		kind, doneEv, errEv = "update", "local-model:updated", "local-model:update-error"
	}
	if !a.lo.modelBusy.CompareAndSwap(false, true) {
		a.localLog("%s %s: REFUSED: a model install is already running", kind, label)
		a.emitLocal(errEv, "a model install is already running")
		return
	}
	a.localLog("%s %s: clicked (context %d)", kind, label, ctxTokens)
	ctx, cancel := context.WithCancel(a.bg())
	a.lo.mu.Lock()
	a.lo.cancelModel = cancel
	if name != "" {
		a.lo.installingID = config.LocalCatalogID(name)
	}
	a.lo.mu.Unlock()
	go func() {
		// The download holds the install slot; an update's check after it
		// doesn't (it can take minutes).
		freed := false
		free := func() {
			if freed {
				return
			}
			freed = true
			cancel()
			a.lo.mu.Lock()
			a.lo.installingID, a.lo.cancelModel = "", nil
			a.lo.mu.Unlock()
			a.lo.modelBusy.Store(false)
		}
		defer free()
		id, err := a.installLocalModel(ctx, tok, ctxTokens)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				err = errors.New("cancelled")
			}
			logErr := err
			if errors.Is(err, errNeedsLitellm) {
				logErr = errors.New("needs-litellm: Commander's model proxy (LiteLLM) isn't installed")
			}
			a.localResult(kind, name, logErr, "")
			a.emitLocal(errEv, err.Error())
			return
		}
		a.localResult(kind, name, nil, "downloaded; added "+id)
		a.emitLocal(doneEv, id)
		if a.lo.afterInstall != nil {
			a.lo.afterInstall(id)
		}
		if update {
			free()
			v, err := a.QualifyLocalModel(id)
			if err != nil {
				a.emitLocal(errEv, "the check after the update failed: "+err.Error())
				return
			}
			a.emitLocal("local-model:checked", map[string]any{"id": id, "roles": v.Roles, "fail": v.Fail})
		}
	}()
}

var errNeedsLitellm = errors.New("needs-litellm")

func (a *App) installLocalModel(ctx context.Context, tok string, ctxTokens int) (string, error) {
	if !a.litellmInstalled() {
		return "", errNeedsLitellm
	}
	e, err := a.pinned(tok)
	if err != nil {
		return "", err
	}
	if e.c.Gated {
		return "", errors.New("gated repos can't be downloaded yet")
	}
	if e.c.Split {
		return "", errors.New("split model files aren't supported by Ollama")
	}
	st := a.LocalOllamaState()
	switch {
	case st.Platform == "intel":
		return "", localollama.ErrIntel
	case st.TooOld:
		return "", fmt.Errorf("your Ollama %s is older than %s; update it", st.Version, st.MinVersion)
	}
	if free := a.localDiskFree(); free > 0 && free < e.c.Size()+2<<30 {
		return "", fmt.Errorf("not enough disk space: %s needs %d bytes free", e.c.Name, e.c.Size()+2<<30)
	}
	// Installing is the user's explicit click, so starting their Ollama is
	// part of what they asked for.
	base, err := a.localRT().Ensure(ctx, true)
	if err != nil {
		return "", fmt.Errorf("couldn't reach or start Ollama: %w", err)
	}
	a.localLog("install %s: downloading from %s", e.c.Name, base)
	pinned, err := localollama.Pull(ctx, a.httpLong(), base, e.c, func(p localollama.PullProgress) {
		a.emitLocal("local-model:progress", p)
	})
	if err != nil {
		return "", err
	}
	// Ollama's per-tensor format: Ollama verified it; Commander pins it by
	// Ollama's own manifest digest instead of the registry's model blob. No
	// digest, no row: a row must never claim a pin it doesn't have.
	tagDigest := ""
	if !pinned {
		if tagDigest = localollama.TagDigest(ctx, a.httpLong(), base, e.c.Name); tagDigest == "" {
			return "", fmt.Errorf("Ollama didn't report %s's digest after the download, so Commander can't pin it; try again", e.c.Name)
		}
	}
	info, _ := ollama.Show(ctx, base, e.c.Name)
	id, err := a.addLocalRow(e.c, info, ctxTokens)
	if err == nil && tagDigest != "" {
		err = a.updateLocalRow(id, func(r *config.Model) { r.LocalDigest = "ollama:" + tagDigest })
	}
	return id, err
}

func (a *App) httpLong() *httpClient { return defaultLongClient }

// addLocalRow records a freshly pulled model: unchecked, no roles yet.
func (a *App) addLocalRow(c localollama.Candidate, info ollama.Info, ctxTokens int) (string, error) {
	id := config.LocalCatalogID(c.Name)
	digest := ""
	for _, l := range c.Layers {
		if l.Kind == "model" {
			digest = l.Digest
		}
	}
	row := config.Model{ID: id, Label: c.Name, Provider: config.ProviderOllamaLocal,
		Upstream: config.NormalizeOllamaUpstream(c.Name), NumCtx: ctxTokens, MaxInputTokens: info.ContextLength,
		Capabilities: info.Capabilities, ThinkingLevels: info.ThinkingLevels, ThinkingDefault: info.ThinkingDefault,
		LocalSize: c.Size(), LocalDigest: digest, LocalSource: c.Source, LocalKVPerToken: localollama.KVPerToken(info.Arch)}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	replaced := false
	for i, m := range next.Models {
		if m.ID == id {
			// An update or reinstall keeps what the model proved until its
			// new check finishes (InstallLocalModel re-runs it).
			row.LocalChecked, row.LocalRoles, row.LocalFail = m.LocalChecked, m.LocalRoles, m.LocalFail
			next.Models[i] = row
			replaced = true
		}
	}
	if !replaced {
		next.Models = append(next.Models, row)
	}
	if err := config.Save(a.configPath, next); err != nil {
		return "", err
	}
	a.cfg = next
	return id, nil
}

// CancelLocalModel stops a running model install; what was downloaded stays,
// so installing again resumes.
func (a *App) CancelLocalModel() {
	a.lo.mu.Lock()
	c := a.lo.cancelModel
	a.lo.mu.Unlock()
	if c != nil {
		c()
	}
}
