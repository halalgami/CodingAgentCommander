package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
)

// "Don't ask again" is saved only once Ollama really started: a failed start
// must not silence the question for next time.
func TestFailedStartDoesNotRemember(t *testing.T) {
	r := newStoppedRig(t)
	apps := filepath.Join(t.TempDir(), "Applications")
	_ = os.MkdirAll(filepath.Join(apps, "Ollama.app"), 0o755)
	d := localollama.Deps{
		Ports: []int{1}, StateDir: filepath.Join(t.TempDir(), "s"), ManagedDir: filepath.Join(t.TempDir(), "m"),
		AppsRoots: []string{apps}, LookPath: func(string) (string, error) { return "", os.ErrNotExist },
		Getenv: func(string) string { return "" }, Open: func(string) error { return errors.New("can't open Ollama") },
		Interfaces: func() ([]localollama.Iface, error) { return nil, nil },
		HTTP:       &http.Client{Timeout: time.Second}, Platform: "ok", StartWait: 200 * time.Millisecond, ManagedPort: 1,
	}
	r.a.lo.rt = localollama.New(d)
	if err := r.a.StartLocalOllama(true); err == nil {
		t.Fatal("start succeeded with nothing to start")
	}
	if r.a.cfg.Local.StartWithoutAsking {
		t.Fatal("a failed start saved don't-ask")
	}
}

// The image helper isn't "ready" while Ollama is known to be stopped.
func TestLocalHelperStoppedIsNotReady(t *testing.T) {
	helper := localRowFor("eyes:4b", "helper")
	a := localApp(t, helper)
	apps := filepath.Join(t.TempDir(), "Applications")
	_ = os.MkdirAll(filepath.Join(apps, "Ollama.app"), 0o755)
	d := noNetworkDeps(t, "ok")
	d.AppsRoots = []string{apps}
	d.HTTP = &http.Client{Timeout: time.Second} // the probe below: loopback port 1, nothing there
	a.lo.rt = localollama.New(d)
	a.lo.rt.State(context.Background())
	s := localStatus(a)
	if s.State != "stopped" || !strings.Contains(s.Detail, "eyes:4b") || !strings.Contains(s.Detail, "isn't running") {
		t.Fatalf("stopped: %+v", s)
	}
}

// Removing a model anyway leaves no profile pointing at it: the profile goes
// back to "needs setup" instead of naming a helper that's gone.
func TestForceRemoveClearsProfileHelper(t *testing.T) {
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(cs[0].Token, 2048)
	em.wait(t, "local-model:done")
	id := config.LocalCatalogID("moondream:latest")
	a.cfg.Profiles = []config.Profile{{ID: "mine", Name: "Mine", ImageText: config.WhereMac, PDF: config.WhereMac,
		ImageHelper: config.Helper{Provider: config.HelperLocal, Model: id}}}
	if v := a.RemoveLocalModel(id, true); !v.Removed {
		t.Fatalf("remove = %+v", v)
	}
	if got := a.cfg.Profiles[0].ImageHelper; got.Model != "" || got.Provider != config.HelperLocal {
		t.Fatalf("profile helper = %+v", got)
	}
	c, err := config.Load(a.configPath)
	if err != nil || len(c.Profiles) != 1 || c.Profiles[0].ImageHelper.Model != "" {
		t.Fatalf("saved = %+v %v", c.Profiles, err)
	}
}
