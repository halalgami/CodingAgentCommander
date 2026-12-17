package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
	"github.com/halalgami/CodingAgentCommander/internal/router"
)

// qualifyDeadline bounds one whole check (proxy start + both checks): a
// hung model can't hold the Add modal for ever.
const qualifyDeadline = 15 * time.Minute

var errCheckCancelled = errors.New("the check was cancelled; the model wasn't marked either way")

// CancelQualifyLocalModel stops a running check (Add modal's Cancel).
func (a *App) CancelQualifyLocalModel() {
	a.lo.mu.Lock()
	c := a.lo.cancelQualify
	a.lo.mu.Unlock()
	if c != nil {
		c()
	}
}

// stopLocalWork ends a running check and its scratch proxy (quit).
func (a *App) stopLocalWork() {
	a.lo.mu.Lock()
	c, stop, pull := a.lo.cancelQualify, a.lo.stopScratch, a.lo.cancelModel
	a.lo.mu.Unlock()
	if pull != nil {
		pull() // a running download: what's on disk stays, so installing again resumes
	}
	if c != nil {
		c()
	}
	if stop != nil {
		stop()
	}
}

// reapQualifyLeftovers removes scratch folders (and their LiteLLM, matched
// by its config path) that a crash left behind.
func (a *App) reapQualifyLeftovers() {
	dirs, _ := filepath.Glob(filepath.Join(a.stateDir(), "qualify-*"))
	for _, d := range dirs {
		router.ReapStale(filepath.Join(d, "litellm.yaml"))
		_ = os.RemoveAll(d)
	}
}

// QualifyView is what a local model proved it can do.
type QualifyView struct {
	Roles       []string `json:"roles"`
	Fail        string   `json:"fail"`
	OfferRemove bool     `json:"offerRemove"`
}

func hasCapability(m config.Model, c string) bool {
	for _, x := range m.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

func (a *App) localRow(id string) (config.Model, error) {
	a.mu.Lock()
	m, ok := a.cfg.Model(id)
	a.mu.Unlock()
	if !ok || m.Provider != config.ProviderOllamaLocal {
		return config.Model{}, fmt.Errorf("no local model %q", id)
	}
	return m, nil
}

// QualifyLocalModel runs the checks that decide where a local model may be
// used, on a private scratch proxy (the shared one is never restarted):
//   - session: reports tools, completes the tool round trip, and was
//     installed with at least 65,536 tokens of context;
//   - helper: reports vision and reads the test image.
//
// Run after a pull and from Manage → Test; the result is saved on the row.
func (a *App) QualifyLocalModel(id string) (QualifyView, error) {
	name := strings.TrimPrefix(id, "local-")
	if m, err := a.localRow(id); err == nil {
		name = m.Label
	}
	a.localLog("check %s: started", name)
	v, err := a.qualifyLocalModel(id)
	switch {
	case err != nil:
		a.localResult("check", name, err, "")
	case len(v.Roles) > 0:
		a.localResult("check", name, nil, "passed: "+strings.Join(v.Roles, ", "))
	default:
		a.localResult("check", name, nil, "didn't pass: "+v.Fail)
	}
	return v, err
}

func (a *App) qualifyLocalModel(id string) (QualifyView, error) {
	m, err := a.localRow(id)
	if err != nil {
		return QualifyView{}, err
	}
	if !a.lo.qualifyBusy.CompareAndSwap(false, true) {
		return QualifyView{}, errors.New("a check is already running")
	}
	defer a.lo.qualifyBusy.Store(false)
	ctx, cancel := context.WithTimeout(a.bg(), qualifyDeadline)
	a.lo.mu.Lock()
	a.lo.cancelQualify, a.lo.checkingID = cancel, id
	a.lo.mu.Unlock()
	defer func() {
		cancel()
		a.lo.mu.Lock()
		a.lo.cancelQualify, a.lo.stopScratch, a.lo.checkingID = nil, nil, ""
		a.lo.mu.Unlock()
	}()
	// A check is the user's own click (Test, or the step after Install).
	base, err := a.localRT().Ensure(ctx, true)
	if err != nil {
		return QualifyView{}, err
	}
	a.mu.Lock()
	m = a.cfg.ResolveModel(m, base)
	a.mu.Unlock()
	dir, err := os.MkdirTemp(a.stateDir(), "qualify-")
	if err != nil {
		_ = os.MkdirAll(a.stateDir(), 0o700)
		if dir, err = os.MkdirTemp(a.stateDir(), "qualify-"); err != nil {
			return QualifyView{}, err
		}
	}
	defer os.RemoveAll(dir)
	start := a.lo.scratch
	if start == nil {
		start = router.StartScratch
	}
	// The checks this model will get, announced step by step
	// (local-model:check-step) so the window can say what it's waiting on.
	shortTrained := m.MaxInputTokens > 0 && m.MaxInputTokens < localollama.SessionMinContext
	runsTools := hasCapability(m, "tools") && m.NumCtx >= localollama.SessionMinContext && !shortTrained
	runsVision := hasCapability(m, "vision")
	of := 0
	if runsTools {
		of++
	}
	if runsVision {
		of++
	}
	step := func(name string, n int) {
		a.emitLocal("local-model:check-step", CheckStepView{ID: id, Step: name, N: n, Of: of})
	}
	step("proxy", 0)
	port, key, stop, err := start(ctx, []config.Model{m}, nil, dir)
	if err != nil {
		if ctx.Err() != nil {
			return QualifyView{}, errCheckCancelled
		}
		return QualifyView{}, err
	}
	a.lo.mu.Lock()
	a.lo.stopScratch = stop
	a.lo.mu.Unlock()
	defer stop()
	if ctx.Err() != nil {
		return QualifyView{}, errCheckCancelled
	}

	var roles, fails []string
	switch {
	case !hasCapability(m, "tools"):
		fails = append(fails, "no tool support")
	case shortTrained:
		fails = append(fails, fmt.Sprintf("trained for %d tokens; sessions need %d", m.MaxInputTokens, localollama.SessionMinContext))
	case m.NumCtx < localollama.SessionMinContext:
		fails = append(fails, fmt.Sprintf("installed with %d tokens of context; sessions need %d", m.NumCtx, localollama.SessionMinContext))
	default:
		step("tools", 1)
		if err := router.QualifyTools(ctx, port, key, m.ID); err != nil {
			fails = append(fails, "no tool calls")
		} else {
			roles = append(roles, "session")
		}
	}
	if runsVision {
		step("vision", of)
		if err := router.QualifyVision(ctx, port, key, m.ID); err != nil {
			fails = append(fails, "didn't read the test image")
		} else {
			roles = append(roles, "helper")
		}
	}
	if ctx.Err() != nil {
		// Cancelled, quit or past the deadline: not a verdict on the model.
		return QualifyView{}, errCheckCancelled
	}
	fail := ""
	if len(roles) == 0 {
		fail = strings.Join(fails, "; ")
	}
	if err := a.updateLocalRow(id, func(r *config.Model) {
		r.LocalChecked, r.LocalRoles, r.LocalFail = true, roles, fail
	}); err != nil {
		return QualifyView{}, err
	}
	return QualifyView{Roles: roles, Fail: fail, OfferRemove: len(roles) == 0}, nil
}

// SetLocalModelContext changes how much context a local model runs with.
// No download: it's Ollama's num_ctx, sent with every request. What the
// model proved at the old size no longer holds, so it is unchecked until
// tested again.
func (a *App) SetLocalModelContext(id string, ctxTokens int) error {
	m, err := a.localRow(id)
	if err != nil {
		return err
	}
	if ctxTokens < 2048 {
		return fmt.Errorf("%d tokens is too little context", ctxTokens)
	}
	if m.MaxInputTokens > 0 && ctxTokens > m.MaxInputTokens {
		return fmt.Errorf("%s was trained for %d tokens; it can't use %d", m.Label, m.MaxInputTokens, ctxTokens)
	}
	err = a.updateLocalRow(id, func(r *config.Model) {
		r.NumCtx, r.LocalChecked, r.LocalRoles, r.LocalFail = ctxTokens, false, nil, ""
	})
	if err == nil {
		a.localLog("context %s: now %d tokens (unchecked until tested)", m.Label, ctxTokens)
	}
	return err
}

// CheckStepView is one step of a running check: proxy (starting a private
// model proxy; N is 0), tools, then vision, N of Of.
type CheckStepView struct {
	ID   string `json:"id"`
	Step string `json:"step"`
	N    int    `json:"n"`
	Of   int    `json:"of"`
}

func (a *App) updateLocalRow(id string, f func(*config.Model)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.Models = append([]config.Model{}, a.cfg.Models...)
	found := false
	for i := range next.Models {
		if next.Models[i].ID == id {
			f(&next.Models[i])
			found = true
		}
	}
	if !found {
		return fmt.Errorf("no local model %q", id)
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	a.cfg = next
	return nil
}

// RemoveView is the result of a remove request.
type RemoveView struct {
	Removed      bool     `json:"removed"`
	NeedsConfirm bool     `json:"needsConfirm"`
	Profiles     []string `json:"profiles"`
	InUse        int      `json:"inUse"`
	Freed        int64    `json:"freed"`
	Error        string   `json:"error"`
}

// RemoveLocalModel deletes a local model from Ollama and the catalog. It
// refuses while a session runs on it, and asks first (needsConfirm) when a
// profile names it as its image helper.
func (a *App) RemoveLocalModel(id string, force bool) RemoveView {
	v, name := a.removeLocalModel(id, force)
	switch {
	case v.Removed:
		a.localResult("remove", name, nil, fmt.Sprintf("removed (freed %d bytes)", v.Freed))
	case v.NeedsConfirm:
		a.localLog("remove %s: asked to confirm (image helper of %s)", name, strings.Join(v.Profiles, ", "))
	case v.Error != "":
		a.localResult("remove", name, errors.New(v.Error), "")
	}
	return v
}

func (a *App) removeLocalModel(id string, force bool) (RemoveView, string) {
	name := strings.TrimPrefix(id, "local-")
	v := a.removeLocalModelInner(id, force, &name)
	return v, name
}

func (a *App) removeLocalModelInner(id string, force bool, label *string) RemoveView {
	m, err := a.localRow(id)
	if err != nil {
		return RemoveView{Error: err.Error()}
	}
	a.mu.Lock()
	inUse := 0
	for _, s := range a.sessions {
		if s != nil && s.Model == id {
			inUse++
		}
	}
	var profiles []string
	for _, p := range a.cfg.Profiles {
		if p.ImageHelper.Provider == config.HelperLocal && p.ImageHelper.Model == id {
			profiles = append(profiles, p.Name)
		}
	}
	a.mu.Unlock()
	name := m.Label
	*label = name
	a.lo.mu.Lock()
	installing, checking := a.lo.installingID == id, a.lo.checkingID == id
	a.lo.mu.Unlock()
	switch {
	case installing:
		return RemoveView{Error: name + " is being installed or updated; cancel that first"}
	case checking:
		return RemoveView{Error: name + " is being checked; cancel the check first"}
	}
	if inUse > 0 {
		return RemoveView{InUse: inUse, Error: fmt.Sprintf("%s is in use by %d session(s)", name, inUse)}
	}
	if len(profiles) > 0 && !force {
		return RemoveView{NeedsConfirm: true, Profiles: profiles}
	}
	if !m.Missing {
		base, err := a.localRT().Ensure(a.bg(), true)
		if err == nil {
			err = localollama.Delete(a.bg(), defaultLongClient, base, strings.TrimPrefix(m.Upstream, config.OllamaUpstreamPrefix))
		}
		if err != nil {
			return RemoveView{Error: err.Error()}
		}
	}
	a.mu.Lock()
	next := a.cfg
	next.Models = nil
	for _, x := range a.cfg.Models {
		if x.ID != id {
			next.Models = append(next.Models, x)
		}
	}
	// Removed anyway: profiles that used it as their image helper go back to
	// "needs setup" rather than naming a model that's gone.
	next.Profiles = append([]config.Profile{}, a.cfg.Profiles...)
	for i, p := range next.Profiles {
		if p.ImageHelper.Provider == config.HelperLocal && p.ImageHelper.Model == id {
			next.Profiles[i].ImageHelper.Model = ""
		}
	}
	if err := config.Save(a.configPath, next); err != nil {
		a.mu.Unlock()
		return RemoveView{Error: err.Error()}
	}
	a.cfg = next
	a.mu.Unlock()
	return RemoveView{Removed: true, Freed: m.LocalSize}
}

// UpdateView says whether the source has a newer version of a local model.
type UpdateView struct {
	Available bool   `json:"available"`
	Size      int64  `json:"size"`
	Token     string `json:"token"` // pass to InstallLocalModel to re-pull or reinstall
	// Unknown: Ollama verified this model itself (per-tensor format, D-E14),
	// so the registry's manifest can't be compared; download again to update.
	Unknown bool `json:"unknown"`
}

// CheckLocalModelUpdate re-reads the model's manifest (on click only) and
// compares its model blob with the installed one.
func (a *App) CheckLocalModelUpdate(id string) (UpdateView, error) {
	m, err := a.localRow(id)
	if err != nil {
		return UpdateView{}, err
	}
	src := a.localSources()
	ctx := a.bg()
	var c localollama.Candidate
	switch {
	case strings.HasPrefix(m.LocalSource, "library:"):
		c, err = src.LibraryCandidate(ctx, strings.TrimPrefix(m.LocalSource, "library:"))
	case strings.HasPrefix(m.LocalSource, "hf:"):
		rest := strings.TrimPrefix(m.LocalSource, "hf:")
		i := strings.LastIndex(rest, ":")
		if i < 0 {
			return UpdateView{}, errors.New("unknown source")
		}
		var cs []localollama.Candidate
		cs, err = src.HFCandidates(ctx, rest[:i])
		for _, x := range cs {
			if x.Name == "hf.co/"+rest {
				c = x
			}
		}
		if err == nil && c.Name == "" {
			err = errors.New("that quantisation is no longer in the repo")
		}
		if err == nil {
			c, err = src.Pin(ctx, c)
		}
	default:
		return UpdateView{}, errors.New("this model wasn't installed by Commander, so there's nothing to compare")
	}
	if err != nil {
		return UpdateView{}, err
	}
	digest := ""
	for _, l := range c.Layers {
		if l.Kind == "model" {
			digest = l.Digest
		}
	}
	// The token is given either way: Reinstall (a model removed outside
	// Commander) pulls the same thing again.
	if strings.HasPrefix(m.LocalDigest, "ollama:") {
		return UpdateView{Unknown: true, Size: c.Size(), Token: a.remember(c)}, nil
	}
	return UpdateView{Available: digest != m.LocalDigest, Size: c.Size(), Token: a.remember(c)}, nil
}
