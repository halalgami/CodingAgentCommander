package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/dochelper"
)

// fakeEnvRunner blocks until release (or ctx cancel) and records what it saw.
type fakeEnvRunner struct {
	mu      sync.Mutex
	release chan struct{}
	answer  string
	err     error
	models  []string
	envs    []map[string]string
	prompts []string
	started chan struct{}
}

func newFakeEnvRunner(answer string) *fakeEnvRunner {
	return &fakeEnvRunner{release: make(chan struct{}), answer: answer, started: make(chan struct{}, 16)}
}

func (f *fakeEnvRunner) RunEnv(ctx context.Context, model string, env map[string]string, prompt, schema string) (json.RawMessage, error) {
	f.mu.Lock()
	f.models = append(f.models, model)
	f.envs = append(f.envs, env)
	f.prompts = append(f.prompts, prompt)
	f.mu.Unlock()
	f.started <- struct{}{}
	select {
	case <-f.release:
	case <-ctx.Done():
		return nil, errors.New("could not run claude: signal: killed")
	}
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(f.answer), nil
}

const goodSummary = `{"gist":"It is a doc.","points":["one","two"]}`

type doneEvt struct {
	id  string
	err error
}

// dhTestApp: one native model, a project with a.md and b.md, a temp store,
// and a done channel fed by the onDone hook.
func dhTestApp(t *testing.T, f *fakeEnvRunner) (*App, string, chan doneEvt) {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{"a.md": "# A\nalpha\n", "b.md": "# B\nbeta\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &App{}
	a.cfg.Models = []config.Model{{ID: "claude-haiku-4-5", Label: "Haiku 4.5", Provider: config.ProviderAnthropic}}
	done := make(chan doneEvt, 16)
	a.dh.runner = f
	a.dh.store = &dochelper.Store{Dir: filepath.Join(t.TempDir(), "dh")}
	a.dh.onDone = func(id string, err error) { done <- doneEvt{id, err} }
	return a, root, done
}

func waitDone(t *testing.T, done chan doneEvt) doneEvt {
	t.Helper()
	select {
	case d := <-done:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("helper call never finished")
		return doneEvt{}
	}
}

func waitStarted(t *testing.T, f *fakeEnvRunner) {
	t.Helper()
	select {
	case <-f.started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner never started")
	}
}

func mustState(t *testing.T, a *App, root, rel string) DocHelperView {
	t.Helper()
	v, err := a.DocHelperState(root, rel)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDocHelperRunSavesSummary(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	id, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	v := mustState(t, a, root, "a.md")
	if len(v.Running) != 1 || v.Running[0].ID != id || v.Running[0].Action != dochelper.ActionSummary {
		t.Fatalf("running = %+v", v.Running)
	}
	close(f.release)
	if d := waitDone(t, done); d.id != id || d.err != nil {
		t.Fatalf("done = %+v", d)
	}
	v = mustState(t, a, root, "a.md")
	if v.Summary == nil {
		t.Fatal("no summary saved")
	}
	if v.Summary.DocHash != dochelper.Hash("# A\nalpha\n") || v.Summary.DocHash != v.CurrentHash {
		t.Fatalf("hash = %q, current %q", v.Summary.DocHash, v.CurrentHash)
	}
	if v.Summary.ModelID != "claude-haiku-4-5" || v.Summary.ModelLabel != "Haiku 4.5" {
		t.Fatalf("model = %q / %q", v.Summary.ModelID, v.Summary.ModelLabel)
	}
	if len(v.Running) != 0 {
		t.Fatalf("still running: %+v", v.Running)
	}
	if !strings.Contains(f.prompts[0], "alpha") || !strings.Contains(f.prompts[0], "a.md") {
		t.Fatal("prompt lacks the doc text or rel path")
	}
}

func TestDocHelperSavesUnderOriginalDocAfterSwitch(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	vb := mustState(t, a, root, "b.md")
	if len(vb.Running) != 0 || vb.Summary != nil {
		t.Fatalf("b.md sees a.md's call: %+v", vb)
	}
	close(f.release)
	waitDone(t, done)
	if mustState(t, a, root, "a.md").Summary == nil {
		t.Fatal("a.md lost its summary")
	}
	if vb := mustState(t, a, root, "b.md"); vb.Summary != nil {
		t.Fatal("summary saved under b.md")
	}
}

func TestDocHelperBadAnswerSavesNothing(t *testing.T) {
	f := newFakeEnvRunner(`{"result":"sorry"}`)
	a, root, done := dhTestApp(t, f)
	close(f.release)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	if d := waitDone(t, done); d.err == nil {
		t.Fatal("bad answer reported no error")
	}
	if v := mustState(t, a, root, "a.md"); v.Summary != nil || len(v.Running) != 0 {
		t.Fatalf("view = %+v", v)
	}
}

func TestDocHelperRunnerErrorPassedThrough(t *testing.T) {
	f := newFakeEnvRunner("")
	f.err = errors.New("Credit balance is too low")
	a, root, done := dhTestApp(t, f)
	close(f.release)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	if d := waitDone(t, done); d.err == nil || d.err.Error() != "Credit balance is too low" {
		t.Fatalf("err = %v", d.err)
	}
}

func TestDocHelperRefusesDuplicateAction(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	_, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err == nil || err.Error() != "Already running" {
		t.Fatalf("err = %v", err)
	}
	// A different action on the same doc is independent.
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionCaveats, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	waitDone(t, done)
	waitDone(t, done)
}

func TestDocHelperCapsAtThree(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	for _, act := range []string{dochelper.ActionSummary, dochelper.ActionCaveats} {
		if _, err := a.DocHelperRun(root, "a.md", act, "claude-haiku-4-5", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DocHelperRun(root, "b.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	_, err := a.DocHelperRun(root, "b.md", dochelper.ActionAsk, "claude-haiku-4-5", "why?")
	if err == nil || err.Error() != "3 helper calls running — wait or cancel one" {
		t.Fatalf("err = %v", err)
	}
	close(f.release)
	for i := 0; i < 3; i++ {
		waitDone(t, done)
	}
}

func TestDocHelperCancelKillsAndSavesNothing(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	id, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	if err := a.DocHelperCancel(id); err != nil {
		t.Fatal(err)
	}
	if d := waitDone(t, done); d.id != id || d.err == nil || d.err.Error() != "Cancelled" {
		t.Fatalf("done = %+v", d)
	}
	if v := mustState(t, a, root, "a.md"); v.Summary != nil || len(v.Running) != 0 {
		t.Fatalf("view = %+v", v)
	}
	if err := a.DocHelperCancel(id); err != nil {
		t.Fatalf("cancel of finished id = %v", err)
	}
	if err := a.DocHelperCancel("nope"); err != nil {
		t.Fatalf("cancel of unknown id = %v", err)
	}
}

func TestDocHelperTooLarge(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	if err := os.WriteFile(filepath.Join(root, "big.md"), []byte(strings.Repeat("x", 204801)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := a.DocHelperRun(root, "big.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err == nil || err.Error() != "Too large for the helper (201 KB, limit 200 KB)" {
		t.Fatalf("err = %v", err)
	}
	v := mustState(t, a, root, "big.md")
	if !v.TooLarge || v.SizeKB != 201 {
		t.Fatalf("view tooLarge=%v sizeKB=%d", v.TooLarge, v.SizeKB)
	}
	// Exactly at the limit is allowed.
	if err := os.WriteFile(filepath.Join(root, "edge.md"), []byte(strings.Repeat("x", 204800)), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := mustState(t, a, root, "edge.md"); v.TooLarge || v.SizeKB != 200 {
		t.Fatalf("edge tooLarge=%v sizeKB=%d", v.TooLarge, v.SizeKB)
	}
}

func TestDocHelperUnknownModel(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	_, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "gone-model", "")
	if err == nil || err.Error() != "That model is no longer configured" {
		t.Fatalf("err = %v", err)
	}
}

func TestDocHelperUnknownAction(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	if _, err := a.DocHelperRun(root, "a.md", "translate", "claude-haiku-4-5", ""); err == nil {
		t.Fatal("unknown action accepted")
	}
}

func TestDocHelperChangedHash(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	// Rewritten while the call runs: the record keeps the hash of what was sent.
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	waitDone(t, done)
	v := mustState(t, a, root, "a.md")
	if v.Summary == nil || v.Summary.DocHash != dochelper.Hash("# A\nalpha\n") {
		t.Fatalf("summary = %+v", v.Summary)
	}
	if v.CurrentHash == v.Summary.DocHash || v.CurrentHash != dochelper.Hash("# A\nchanged\n") {
		t.Fatalf("current %q vs saved %q", v.CurrentHash, v.Summary.DocHash)
	}
}

func TestDocHelperAskRequiresQuestion(t *testing.T) {
	f := newFakeEnvRunner(`{"answer":"Because."}`)
	a, root, done := dhTestApp(t, f)
	_, err := a.DocHelperRun(root, "a.md", dochelper.ActionAsk, "claude-haiku-4-5", "   ")
	if err == nil || err.Error() != "Type a question first" {
		t.Fatalf("err = %v", err)
	}
	close(f.release)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionAsk, "claude-haiku-4-5", "why?"); err != nil {
		t.Fatal(err)
	}
	waitDone(t, done)
	v := mustState(t, a, root, "a.md")
	if len(v.Asks) != 1 || v.Asks[0].Question != "why?" {
		t.Fatalf("asks = %+v", v.Asks)
	}
}

func TestDocHelperUsesNativeEnv(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	close(f.release)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	waitDone(t, done)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.envs[0]["ANTHROPIC_MODEL"] != "claude-haiku-4-5" || f.models[0] != "claude-haiku-4-5" {
		t.Fatalf("env %v model %q", f.envs[0], f.models[0])
	}
}

func TestDocHelperViewWireShape(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	b, err := json.Marshal(mustState(t, a, root, "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"summary":null`, `"caveats":null`, `"asks":[]`, `"running":[]`, `"currentHash":"`, `"tooLarge":false`, `"sizeKB":1`} {
		if !strings.Contains(s, want) {
			t.Fatalf("%s missing %s", s, want)
		}
	}
	rb, _ := json.Marshal(HelperRunning{ID: "i", Action: "summary", Question: "q", ModelID: "m", Started: 1})
	if string(rb) != `{"id":"i","action":"summary","question":"q","modelId":"m","started":1}` {
		t.Fatalf("running wire = %s", rb)
	}
}

// Cancel that lands after the runner answered still saves nothing.
func TestDocHelperCancelAfterAnswerSavesNothing(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	gate := make(chan struct{})
	a.dh.runner = runnerFunc(func(ctx context.Context) (json.RawMessage, error) {
		<-gate
		<-ctx.Done() // cancelled, but the runner still returns a good answer
		return json.RawMessage(goodSummary), nil
	})
	id, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err != nil {
		t.Fatal(err)
	}
	a.DocHelperCancel(id)
	close(gate)
	if d := waitDone(t, done); d.err == nil || d.err.Error() != "Cancelled" {
		t.Fatalf("done = %+v", d)
	}
	if v := mustState(t, a, root, "a.md"); v.Summary != nil {
		t.Fatal("cancelled call saved a summary")
	}
}

type runnerFunc func(ctx context.Context) (json.RawMessage, error)

func (r runnerFunc) RunEnv(ctx context.Context, _ string, _ map[string]string, _, _ string) (json.RawMessage, error) {
	return r(ctx)
}

// App quit (the "ai calls" shutdown step) cancels running calls without
// waiting; they end Cancelled and save nothing.
func TestDocHelperQuitCancelsAll(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	for _, rel := range []string{"a.md", "b.md"} {
		if _, err := a.DocHelperRun(root, rel, dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
			t.Fatal(err)
		}
		waitStarted(t, f)
	}
	var quit func()
	for _, st := range a.shutdownSteps() {
		if st.name == "ai calls" {
			quit = st.fn
		}
	}
	if quit == nil {
		t.Fatal("no ai calls shutdown step")
	}
	returned := make(chan struct{})
	go func() { quit(); close(returned) }()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("shutdown step blocked")
	}
	for i := 0; i < 2; i++ {
		if d := waitDone(t, done); d.err == nil || d.err.Error() != "Cancelled" {
			t.Fatalf("done = %+v", d)
		}
	}
	for _, rel := range []string{"a.md", "b.md"} {
		if v := mustState(t, a, root, rel); v.Summary != nil || len(v.Running) != 0 {
			t.Fatalf("%s view = %+v", rel, v)
		}
	}
}

func TestDocHelperEnvErrorReleasesSlot(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	a.dh.env = func(config.Model) (map[string]string, error) {
		return nil, errors.New("router could not start")
	}
	_, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err == nil || err.Error() != "router could not start" {
		t.Fatalf("err = %v", err)
	}
	if v := mustState(t, a, root, "a.md"); len(v.Running) != 0 {
		t.Fatalf("slot kept: %+v", v.Running)
	}
	a.dh.env = nil
	close(f.release)
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatalf("second run refused: %v", err)
	}
	waitDone(t, done)
}

// A click that lands after quit began must not build the environment (a routed
// model would restart LiteLLM mid-shutdown).
func TestDocHelperRefusedAfterQuit(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	called := false
	a.dh.env = func(config.Model) (map[string]string, error) {
		called = true
		return nil, nil
	}
	a.aiCancelAll()
	_, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", "")
	if err == nil || err.Error() != "Commander is quitting" {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("env hook ran during quit")
	}
	if v := mustState(t, a, root, "a.md"); len(v.Running) != 0 {
		t.Fatalf("slot kept: %+v", v.Running)
	}
}

// A failed call's error stays on its document and action until the next run of
// that action starts or one succeeds; a Cancel leaves none.
func TestDocHelperKeepsLastError(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	f.err = errors.New("claude exited 1: quota")
	a, root, done := dhTestApp(t, f)
	run := func() {
		t.Helper()
		if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
			t.Fatal(err)
		}
		waitStarted(t, f)
	}
	run()
	f.release <- struct{}{}
	waitDone(t, done)
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 1 || got["summary"] != "claude exited 1: quota" {
		t.Fatalf("a.md errors = %v", got)
	}
	if got := mustState(t, a, root, "b.md").Errors; got == nil || len(got) != 0 {
		t.Fatalf("b.md errors = %#v", got)
	}
	// A new run clears it as it starts.
	run()
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 0 {
		t.Fatalf("errors while re-running = %v", got)
	}
	// ... and a success keeps it clear.
	f.mu.Lock()
	f.err = nil
	f.mu.Unlock()
	f.release <- struct{}{}
	if d := waitDone(t, done); d.err != nil {
		t.Fatal(d.err)
	}
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 0 {
		t.Fatalf("errors after success = %v", got)
	}
}

func TestDocHelperSuccessClearsError(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	abs, err := docPath(root, "a.md")
	if err != nil {
		t.Fatal(err)
	}
	a.dhSetError(abs, dochelper.ActionSummary, "old failure")
	a.dhSetError(abs, dochelper.ActionCaveats, "other action")
	// The run clears its action's error as it starts; prove success clears it
	// too by re-setting it while the call is in flight.
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	a.dhSetError(abs, dochelper.ActionSummary, "old failure")
	close(f.release)
	if d := waitDone(t, done); d.err != nil {
		t.Fatal(d.err)
	}
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 1 || got["caveats"] != "other action" {
		t.Fatalf("errors = %v", got)
	}
}

func TestDocHelperCancelLeavesNoError(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, done := dhTestApp(t, f)
	id, err := a.DocHelperRun(root, "a.md", dochelper.ActionAsk, "claude-haiku-4-5", "why?")
	if err != nil {
		t.Fatal(err)
	}
	waitStarted(t, f)
	a.DocHelperCancel(id)
	if d := waitDone(t, done); d.err == nil || d.err.Error() != "Cancelled" {
		t.Fatalf("done = %+v", d)
	}
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 0 {
		t.Fatalf("errors = %v", got)
	}
}

func TestDocHelperErrorsWireIsObject(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	b, err := json.Marshal(mustState(t, a, root, "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"errors":{}`) {
		t.Fatalf("wire = %s", b)
	}
}

// An environment failure (e.g. the router would not start) is kept like a
// runner failure, so it still shows when the user comes back to the doc.
func TestDocHelperEnvErrorKept(t *testing.T) {
	f := newFakeEnvRunner(goodSummary)
	a, root, _ := dhTestApp(t, f)
	a.dh.env = func(config.Model) (map[string]string, error) {
		return nil, errors.New("router could not start")
	}
	if _, err := a.DocHelperRun(root, "a.md", dochelper.ActionSummary, "claude-haiku-4-5", ""); err == nil {
		t.Fatal("env failure not returned")
	}
	if got := mustState(t, a, root, "a.md").Errors; len(got) != 1 || got["summary"] != "router could not start" {
		t.Fatalf("errors = %v", got)
	}
}
