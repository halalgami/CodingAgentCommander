package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// Review 2026-12-15 (features): an install from the add window must not
// also start Go's own check (two checks raced; one lost with a bogus error).
// Updates from Manage run their check in Go and say so with their own events.
func TestInstallDoesNotCheckUpdateDoes(t *testing.T) {
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(cs[0].Token, 2048)
	em.wait(t, "local-model:")
	port, started, _ := fakeLLM(t, true, true)
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		*started++
		return port, "k", func() {}, nil
	}
	em2 := &recEmit{}
	a.emitter = em2
	a.InstallLocalModel(cs[0].Token, 2048) // a reinstall from the add window
	em2.wait(t, "local-model:")
	time.Sleep(200 * time.Millisecond)
	if *started != 0 || em2.has("local-model:checked") {
		t.Fatalf("an add-window install ran Go's check (started %d)", *started)
	}
	em3 := &recEmit{}
	a.emitter = em3
	a.UpdateLocalModel(cs[0].Token, 2048)
	if !em3.waitFor(t, "local-model:checked") || !em3.has("local-model:updated") || em3.has("local-model:done") {
		t.Fatalf("update events = %v", em3.evts)
	}
}

// Review (features): a model trained for less than sessions need never gets
// the session role, whatever context it was installed with.
func TestSessionRoleNeedsTrainedContext(t *testing.T) {
	row := unchecked("short:8b", "tools")
	row.MaxInputTokens = 40960
	a, _, _ := qualifyRig(t, true, false, row)
	v, err := a.QualifyLocalModel(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Roles) != 0 || !strings.Contains(v.Fail, "trained for 40960 tokens") {
		t.Fatalf("view = %+v", v)
	}
}

// Review (features): removing is refused while that model is being
// installed or checked (the row came back after the pull, or the pull broke).
func TestRemoveRefusedWhileBusy(t *testing.T) {
	row := unchecked("m:1b", "tools")
	a := localApp(t, row)
	a.lo.installingID = row.ID
	if v := a.RemoveLocalModel(row.ID, true); v.Removed || !strings.Contains(v.Error, "being installed") {
		t.Fatalf("during install: %+v", v)
	}
	a.lo.installingID, a.lo.checkingID = "", row.ID
	if v := a.RemoveLocalModel(row.ID, true); v.Removed || !strings.Contains(v.Error, "being checked") {
		t.Fatalf("during check: %+v", v)
	}
}

// Review (UI): a model installed with too little context can be given more
// without downloading it again; it's then unchecked until tested.
func TestSetLocalModelContext(t *testing.T) {
	row := localRowFor("m:9b", "helper")
	row.NumCtx, row.MaxInputTokens = 8192, 262144
	a := localApp(t, row)
	if err := a.SetLocalModelContext(row.ID, 65536); err != nil {
		t.Fatal(err)
	}
	got, _ := a.cfg.Model(row.ID)
	if got.NumCtx != 65536 || got.LocalChecked || len(got.LocalRoles) != 0 {
		t.Fatalf("row = %+v", got)
	}
	if err := a.SetLocalModelContext(row.ID, 524288); err == nil {
		t.Fatal("accepted more than the model was trained for")
	}
	if err := a.SetLocalModelContext(row.ID, 1024); err == nil {
		t.Fatal("accepted a tiny context")
	}
}

// Review (features): a warm-up that finds the model gone marks it missing,
// so Manage offers Reinstall as the message says.
func TestWarmUpMissingModelMarksRow(t *testing.T) {
	r := newStoppedRig(t)
	r.a.cfg.Local.StartWithoutAsking = true
	if err := r.a.ensureLocal(r.row); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.status[strings.TrimPrefix(r.row.Upstream, config.OllamaUpstreamPrefix)] = 404
	r.mu.Unlock()
	if err := r.a.warmLocal(r.row); err == nil || !strings.Contains(err.Error(), "Reinstall") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := r.a.cfg.Model(r.row.ID); !got.Missing {
		t.Fatal("row not marked missing")
	}
}

// Review (security): a per-tensor pull whose digest Ollama won't report is
// refused rather than saved with an empty "ollama:" pin.
func TestPerTensorWithoutDigestRefused(t *testing.T) {
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	stream := `{"status":"pulling manifest"}
{"status":"pulling model","digest":"sha256:model","total":1,"completed":1}
{"status":"success"}`
	a, em := installRigStream(t, []byte(stream))
	cs, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(cs[0].Token, 2048)
	if ev, d := em.wait(t, "local-model:"); ev != "local-model:error" || !strings.Contains(d.(string), "digest") {
		t.Fatalf("got %s %v", ev, d)
	}
	if _, ok := a.cfg.Model(config.LocalCatalogID("moondream:latest")); ok {
		t.Fatal("row saved without a pin")
	}
}

// Review (security): server text can't forge extra log lines.
func TestLocalLogKeepsOneLinePerEntry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a := localApp(t)
	a.localResult("install", "m:1b", errFrom("bad\n2026-01-01T00:00:00Z install x: downloaded\r"), "")
	if log := readLocalLog(t, dir); strings.Count(log, "\n") != 1 {
		t.Fatalf("log = %q", log)
	}
}

type strErr string

func (e strErr) Error() string { return string(e) }
func errFrom(s string) error   { return strErr(s) }

// Review (performance): an update's check (up to 15 minutes) doesn't hold
// the install slot; another install can start meanwhile.
func TestUpdateCheckFreesInstallSlot(t *testing.T) {
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	release := make(chan struct{})
	inCheck := make(chan struct{}, 1)
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		inCheck <- struct{}{}
		<-release
		return 0, "", func() {}, context.Canceled
	}
	a.UpdateLocalModel(cs[0].Token, 2048)
	select {
	case <-inCheck:
	case <-time.After(5 * time.Second):
		t.Fatal("the check never started")
	}
	busy := a.lo.modelBusy.Load()
	close(release)
	em.waitFor(t, "local-model:update-error")
	if busy {
		t.Fatal("the install slot stayed taken during the check")
	}
}
