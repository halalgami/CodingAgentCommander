package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/halalgami/CodingAgentCommander/internal/askai"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/dochelper"
)

// helperMaxCalls is the app-wide cap on concurrent doc-helper calls.
const helperMaxCalls = 3

// docHelperState holds the doc helper's in-flight calls. Calls live here, not
// in the view: closing the panel or switching documents does not cancel them.
type docHelperState struct {
	mu     sync.Mutex
	runner askai.EnvRunner  // nil → askai.Claude{}
	store  *dochelper.Store // nil → dochelper.DefaultDir()
	calls  map[string]*helperCall
	onDone func(id string, err error) // tests: called when a call finishes
	// env builds a call's environment; nil → a.helperEnv (tests replace it).
	env func(config.Model) (map[string]string, error)
	// errs is the last failure per document (abs path) and action, kept in
	// memory only so it survives leaving the document. Never written to disk.
	errs map[string]map[string]string
}

type helperCall struct {
	ID, Abs, Root, Rel, Action, Question, ModelID string
	Started                                       int64
	cancel                                        context.CancelFunc
}

// HelperRunning is one in-flight call as the view sees it.
type HelperRunning struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Question string `json:"question"`
	ModelID  string `json:"modelId"`
	Started  int64  `json:"started"`
}

// DocHelperView is everything the helper panel shows for one document.
type DocHelperView struct {
	Summary     *dochelper.Record  `json:"summary"`
	Caveats     *dochelper.Record  `json:"caveats"`
	Asks        []dochelper.Record `json:"asks"`
	CurrentHash string             `json:"currentHash"`
	Running     []HelperRunning    `json:"running"`
	TooLarge    bool               `json:"tooLarge"`
	SizeKB      int                `json:"sizeKB"`
	// Errors is the last failure per action ("summary", "caveats", "ask")
	// since the app started; always an object, never null.
	Errors map[string]string `json:"errors"`
}

func helperKB(n int) int { return (n + 1023) / 1024 }

func (a *App) dhDeps() (askai.EnvRunner, dochelper.Store) {
	a.dh.mu.Lock()
	defer a.dh.mu.Unlock()
	if a.dh.runner == nil {
		a.dh.runner = askai.Claude{}
	}
	if a.dh.store == nil {
		a.dh.store = &dochelper.Store{Dir: dochelper.DefaultDir()}
	}
	return a.dh.runner, *a.dh.store
}

// dhSetError records (msg != "") or clears (msg == "") the last error of one
// action on one document.
func (a *App) dhSetError(abs, action, msg string) {
	a.dh.mu.Lock()
	defer a.dh.mu.Unlock()
	a.dhSetErrorLocked(abs, action, msg)
}

// dhSetErrorLocked is dhSetError for a caller holding a.dh.mu.
func (a *App) dhSetErrorLocked(abs, action, msg string) {
	if msg == "" {
		if m := a.dh.errs[abs]; m != nil {
			delete(m, action)
			if len(m) == 0 {
				delete(a.dh.errs, abs)
			}
		}
		return
	}
	if a.dh.errs == nil {
		a.dh.errs = map[string]map[string]string{}
	}
	if a.dh.errs[abs] == nil {
		a.dh.errs[abs] = map[string]string{}
	}
	a.dh.errs[abs][action] = msg
}

func newHelperID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("h%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// DocHelperRun starts a helper call on one document and returns its id. The
// result is saved under the document it was started on and announced with a
// "dochelper:done" event; the caller does not wait for it.
func (a *App) DocHelperRun(root, rel, action, modelID, question string) (string, error) {
	switch action {
	case dochelper.ActionSummary, dochelper.ActionCaveats:
		question = ""
	case dochelper.ActionAsk:
		question = strings.TrimSpace(question)
		if question == "" {
			return "", errors.New("Type a question first")
		}
	default:
		return "", fmt.Errorf("unknown helper action %q", action)
	}
	if a.aiRoot().Err() != nil {
		return "", errors.New("Commander is quitting")
	}
	m, ok := a.modelByID(modelID)
	if !ok {
		return "", errors.New("That model is no longer configured")
	}
	label := m.Label
	if label == "" {
		label = m.ID
	}
	abs, err := docPath(root, rel)
	if err != nil {
		return "", err
	}
	text, err := readDocSource(root, rel)
	if err != nil {
		return "", err
	}
	if len(text) > dochelper.MaxBytes {
		return "", fmt.Errorf("Too large for the helper (%d KB, limit %d KB)", helperKB(len(text)), dochelper.MaxBytes/1024)
	}
	runner, store := a.dhDeps()

	ctx, cancel := context.WithCancel(a.aiRoot())
	c := &helperCall{ID: newHelperID(), Abs: abs, Root: root, Rel: rel, Action: action,
		Question: question, ModelID: m.ID, Started: time.Now().UnixMilli(), cancel: cancel}
	a.dh.mu.Lock()
	for _, o := range a.dh.calls {
		if o.Abs == abs && o.Action == action {
			a.dh.mu.Unlock()
			cancel()
			return "", errors.New("Already running")
		}
	}
	if len(a.dh.calls) >= helperMaxCalls {
		a.dh.mu.Unlock()
		cancel()
		return "", fmt.Errorf("%d helper calls running — wait or cancel one", helperMaxCalls)
	}
	if a.dh.calls == nil {
		a.dh.calls = map[string]*helperCall{}
	}
	a.dh.calls[c.ID] = c
	a.dhSetErrorLocked(abs, action, "") // a retry clears the last failure
	a.dh.mu.Unlock()

	// The slot is held while the environment is built: a routed model may
	// start the router, and a second click meanwhile must still be refused.
	a.dh.mu.Lock()
	envFn := a.dh.env
	a.dh.mu.Unlock()
	if envFn == nil {
		envFn = a.helperEnv
	}
	env, err := envFn(m)
	if err != nil {
		a.dhRemove(c.ID)
		a.dhSetError(abs, action, err.Error()) // still shown after leaving the doc
		cancel()
		return "", err
	}

	hash := dochelper.Hash(text)
	prompt := dochelper.Prompt(action, rel, docType(rel), text, question)
	schema := dochelper.Schema(action)
	go func() {
		defer cancel()
		raw, err := runner.RunEnv(ctx, m.ID, env, prompt, schema)
		var res json.RawMessage
		if err == nil {
			res, err = dochelper.Parse(action, raw)
		}
		// Checked immediately before saving: a Cancel (or quit) observed here
		// saves nothing, whatever the runner returned. A cancel landing while
		// Add is writing cannot undo that save.
		if errors.Is(ctx.Err(), context.Canceled) {
			err = errors.New("Cancelled")
		}
		if err == nil {
			err = store.Add(abs, dochelper.Record{Action: action, ModelID: m.ID, ModelLabel: label,
				DocHash: hash, Question: question, Created: time.Now().UnixMilli(), Result: res})
		}
		a.dhFinish(c, err)
	}()
	return c.ID, nil
}

func (a *App) dhRemove(id string) {
	a.dh.mu.Lock()
	delete(a.dh.calls, id)
	a.dh.mu.Unlock()
}

// dhFinish drops the call, keeps or clears its error, and announces its end.
// Both happen first so a view refreshed on the event shows the outcome. A
// Cancel is not a failure: it leaves no error behind.
func (a *App) dhFinish(c *helperCall, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	a.dh.mu.Lock()
	delete(a.dh.calls, c.ID)
	if msg != "Cancelled" {
		a.dhSetErrorLocked(c.Abs, c.Action, msg)
	}
	hook := a.dh.onDone
	a.dh.mu.Unlock()
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "dochelper:done", map[string]any{
			"id": c.ID, "root": c.Root, "rel": c.Rel, "action": c.Action, "error": msg})
	}
	if hook != nil {
		hook(c.ID, err)
	}
}

// DocHelperCancel kills one running call; nothing is saved. An unknown or
// already finished id is not an error.
func (a *App) DocHelperCancel(id string) error {
	a.dh.mu.Lock()
	c := a.dh.calls[id]
	a.dh.mu.Unlock()
	if c != nil {
		c.cancel()
	}
	return nil
}

// DocHelperState returns the saved results and running calls for a document.
func (a *App) DocHelperState(root, rel string) (DocHelperView, error) {
	abs, err := docPath(root, rel)
	if err != nil {
		return DocHelperView{}, err
	}
	text, err := readDocSource(root, rel)
	if err != nil {
		return DocHelperView{}, err
	}
	_, store := a.dhDeps()
	f, err := store.Load(abs)
	if errors.Is(err, dochelper.ErrCorrupt) {
		f, err = dochelper.File{}, nil // a corrupt file shows as nothing saved
	}
	if err != nil {
		return DocHelperView{}, err
	}
	v := DocHelperView{Summary: f.Summary, Caveats: f.Caveats, Asks: f.Asks,
		CurrentHash: dochelper.Hash(text), Running: []HelperRunning{}, Errors: map[string]string{},
		TooLarge: len(text) > dochelper.MaxBytes, SizeKB: helperKB(len(text))}
	if v.Asks == nil {
		v.Asks = []dochelper.Record{}
	}
	a.dh.mu.Lock()
	for action, msg := range a.dh.errs[abs] {
		v.Errors[action] = msg
	}
	for _, c := range a.dh.calls {
		if c.Abs == abs {
			v.Running = append(v.Running, HelperRunning{ID: c.ID, Action: c.Action,
				Question: c.Question, ModelID: c.ModelID, Started: c.Started})
		}
	}
	a.dh.mu.Unlock()
	sort.Slice(v.Running, func(i, j int) bool {
		if v.Running[i].Started != v.Running[j].Started {
			return v.Running[i].Started < v.Running[j].Started
		}
		return v.Running[i].ID < v.Running[j].ID
	})
	return v, nil
}
