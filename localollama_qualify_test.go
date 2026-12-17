package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/router/qualify"
)

// fakeLLM stands in for the scratch proxy: tools and vision answers chosen per test.
func fakeLLM(t *testing.T, tools, vision bool) (port int, started *int, stopped *int) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var content []map[string]any
		switch {
		case strings.Contains(string(b), `"type":"image"`):
			word := "I can't see images."
			if vision {
				word = qualify.Word
			}
			content = []map[string]any{{"type": "text", "text": word}}
		case strings.Contains(string(b), "tool_result"):
			content = []map[string]any{{"type": "text", "text": "periwinkle"}}
		case tools:
			content = []map[string]any{{"type": "tool_use", "id": "t1", "name": "Read", "input": map[string]any{"file_path": "notes.txt"}}}
		default:
			content = []map[string]any{{"type": "text", "text": "I can't use tools."}}
		}
		json.NewEncoder(w).Encode(map[string]any{"content": content})
	}))
	t.Cleanup(s.Close)
	var st, sp int
	return s.Listener.Addr().(*net.TCPAddr).Port, &st, &sp
}

func qualifyRig(t *testing.T, tools, vision bool, row config.Model) (*App, *int, *int) {
	a, _ := installRig(t)
	a.cfg.Models = append(a.cfg.Models, row)
	port, started, stopped := fakeLLM(t, tools, vision)
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		*started++
		if len(models) != 1 || models[0].ID != row.ID || !strings.HasPrefix(models[0].APIBase, "http://127.0.0.1:") {
			t.Errorf("scratch got %+v", models)
		}
		return port, "k", func() { *stopped++ }, nil
	}
	return a, started, stopped
}

func unchecked(name string, caps ...string) config.Model {
	return config.Model{ID: config.LocalCatalogID(name), Label: name, Provider: config.ProviderOllamaLocal,
		Upstream: "ollama_chat/" + name, NumCtx: 65536, Capabilities: caps, LocalSize: 5_000_000_000}
}

func TestQualifyAssignsRoles(t *testing.T) {
	cases := []struct {
		name          string
		caps          []string
		tools, vision bool
		numCtx        int
		want          string
		offerRemove   bool
	}{
		{"both", []string{"completion", "tools", "vision"}, true, true, 65536, "session,helper", false},
		{"tools only", []string{"tools"}, true, false, 65536, "session", false},
		{"vision claims but can't", []string{"vision"}, false, false, 65536, "", true},
		{"tools but small ctx", []string{"tools"}, true, false, 32768, "", true},
		{"no tools cap", []string{"completion"}, true, false, 65536, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := unchecked("m:1b", c.caps...)
			row.NumCtx = c.numCtx
			a, started, stopped := qualifyRig(t, c.tools, c.vision, row)
			v, err := a.QualifyLocalModel(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(v.Roles, ",") != c.want || v.OfferRemove != c.offerRemove {
				t.Fatalf("view = %+v", v)
			}
			got, _ := a.cfg.Model(row.ID)
			if !got.LocalChecked || strings.Join(got.LocalRoles, ",") != c.want {
				t.Fatalf("row = %+v", got)
			}
			if c.want == "" && got.LocalFail == "" {
				t.Fatal("no reason recorded")
			}
			if *started != *stopped {
				t.Fatalf("scratch started %d stopped %d", *started, *stopped)
			}
			if a.router != nil {
				t.Fatal("qualification touched the shared proxy")
			}
		})
	}
}

func TestRemoveLocalModelGuards(t *testing.T) {
	row := unchecked("eyes:4b", "vision")
	row.LocalChecked, row.LocalRoles = true, []string{"helper"}
	a, _, _ := qualifyRig(t, false, true, row)
	a.sessions = map[string]*sessionRec{"@1": {Name: "s", Model: row.ID}}
	if v := a.RemoveLocalModel(row.ID, false); v.Removed || v.InUse != 1 || v.Error == "" {
		t.Fatalf("in use: %+v", v)
	}
	a.sessions = map[string]*sessionRec{}
	a.cfg.Profiles = []config.Profile{{ID: "p", Name: "Private", ImageHelper: config.Helper{Provider: config.HelperLocal, Model: row.ID}}}
	v := a.RemoveLocalModel(row.ID, false)
	if v.Removed || !v.NeedsConfirm || len(v.Profiles) != 1 || v.Profiles[0] != "Private" {
		t.Fatalf("profile guard: %+v", v)
	}
	v = a.RemoveLocalModel(row.ID, true)
	if !v.Removed || v.Freed != 5_000_000_000 {
		t.Fatalf("forced: %+v", v)
	}
	if _, ok := a.cfg.Model(row.ID); ok {
		t.Fatal("row kept")
	}
}

func TestCheckLocalModelUpdate(t *testing.T) {
	a, _ := installRig(t)
	row := unchecked("moondream:latest", "vision")
	row.LocalSource = "library:moondream:latest"
	row.LocalDigest = "sha256:e554c6b9de016673fd2c732e0342967727e9659ca5f853a4947cc96263fa602b"
	a.cfg.Models = append(a.cfg.Models, row)
	v, err := a.CheckLocalModelUpdate(row.ID)
	if err != nil || v.Available || v.Token == "" {
		t.Fatalf("same digest: %+v %v (a token is still given, for Reinstall)", v, err)
	}
	a.cfg.Models[len(a.cfg.Models)-1].LocalDigest = "sha256:old"
	v, err = a.CheckLocalModelUpdate(row.ID)
	if err != nil || !v.Available || v.Size != 1738451197 || v.Token == "" {
		t.Fatalf("new digest: %+v %v", v, err)
	}
}

// Review 3: quitting during a check stops its scratch proxy; a crash's
// leftover qualify-* folder is removed at the next start.
func TestShutdownStopsScratchProxy(t *testing.T) {
	row := unchecked("m:1b", "tools")
	a, started, stopped := qualifyRig(t, true, false, row)
	block := make(chan struct{})
	inner := a.lo.scratch
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		port, key, stop, err := inner(ctx, models, env, dir)
		close(block)
		<-ctx.Done() // the check hangs until cancelled
		return port, key, stop, err
	}
	done := make(chan error, 1)
	go func() { _, err := a.QualifyLocalModel(row.ID); done <- err }()
	<-block
	for _, st := range a.shutdownSteps() {
		if st.name == "local ollama" {
			st.fn()
		}
	}
	if err := <-done; err == nil {
		t.Fatal("a check cut short by quit reported success")
	}
	if *started != *stopped {
		t.Fatalf("scratch started %d stopped %d", *started, *stopped)
	}
}

func TestReapQualifyLeftovers(t *testing.T) {
	a, _ := installRig(t)
	left := filepath.Join(a.stateDir(), "qualify-123")
	_ = os.MkdirAll(left, 0o700)
	a.reapQualifyLeftovers()
	if _, err := os.Stat(left); err == nil {
		t.Fatal("leftover qualify folder kept")
	}
}

// Review 4: a check can be cancelled, runs once at a time, and stops early
// once it can no longer pass.
func TestQualifyCancelAndSingleFlight(t *testing.T) {
	row := unchecked("m:1b", "tools")
	a, _, _ := qualifyRig(t, true, false, row)
	gate := make(chan struct{})
	inner := a.lo.scratch
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		close(gate)
		<-ctx.Done()
		return inner(ctx, models, env, dir)
	}
	done := make(chan error, 1)
	go func() { _, err := a.QualifyLocalModel(row.ID); done <- err }()
	<-gate
	if _, err := a.QualifyLocalModel(row.ID); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("second concurrent check: %v", err)
	}
	a.CancelQualifyLocalModel()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("cancelled check err = %v", err)
	}
	got, _ := a.cfg.Model(row.ID)
	if got.LocalChecked {
		t.Fatal("a cancelled check was saved as a result")
	}
}

// Review 5: an update or reinstall keeps the model's roles until its new
// check finishes, and runs that check itself (Manage has no modal listening).
func TestUpdateKeepsRolesAndRechecks(t *testing.T) {
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	old := config.Model{ID: config.LocalCatalogID("moondream:latest"), Label: "moondream:latest", Provider: config.ProviderOllamaLocal,
		Upstream: "ollama_chat/moondream:latest", NumCtx: 2048, LocalChecked: true, LocalRoles: []string{"helper"}, LocalDigest: "sha256:old"}
	a.cfg.Models = append(a.cfg.Models, old)
	port, _, _ := fakeLLM(t, false, true)
	checked := make(chan struct{}, 1)
	a.lo.scratch = func(ctx context.Context, models []config.Model, env []string, dir string) (int, string, func(), error) {
		return port, "k", func() { checked <- struct{}{} }, nil
	}
	a.UpdateLocalModel(cs[0].Token, 2048)
	if !em.waitFor(t, "local-model:updated") {
		t.Fatalf("no update event: %v", em.evts)
	}
	mid, _ := a.cfg.Model(old.ID)
	if !mid.LocalChecked || strings.Join(mid.LocalRoles, ",") != "helper" {
		t.Fatalf("roles dropped during the update: %+v", mid)
	}
	select {
	case <-checked:
	case <-time.After(5 * time.Second):
		t.Fatal("no re-check after the update")
	}
	if !em.waitFor(t, "local-model:checked") {
		t.Fatal("no local-model:checked event")
	}
}

// D-E14: a model Ollama verified itself (per-tensor format) can't be compared
// with the registry; the update check says so and offers a fresh download.
func TestUpdateCheckForOllamaVerifiedModel(t *testing.T) {
	a, _ := installRig(t)
	row := unchecked("moondream:latest", "vision")
	row.LocalSource = "library:moondream:latest"
	row.LocalDigest = "ollama:abc123"
	a.cfg.Models = append(a.cfg.Models, row)
	v, err := a.CheckLocalModelUpdate(row.ID)
	if err != nil || v.Available || !v.Unknown || v.Token == "" {
		t.Fatalf("view = %+v %v", v, err)
	}
}
