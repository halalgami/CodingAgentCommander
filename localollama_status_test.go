package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/localollama"
)

// noNetwork fails the test if anything dials.
func noNetworkDeps(t *testing.T, platform string) localollama.Deps {
	return localollama.Deps{
		Ports: []int{1}, StateDir: filepath.Join(t.TempDir(), "s"), ManagedDir: filepath.Join(t.TempDir(), "m"),
		LookPath: func(string) (string, error) { return "", os.ErrNotExist }, Getenv: func(string) string { return "" },
		Open:       func(string) error { return os.ErrPermission },
		Interfaces: func() ([]localollama.Iface, error) { return nil, nil },
		HTTP:       &http.Client{Transport: noNetRT{t}, Timeout: time.Second}, Platform: platform, StartWait: time.Second,
	}
}

type noNetRT struct{ t *testing.T }

func (f noNetRT) RoundTrip(*http.Request) (*http.Response, error) {
	f.t.Fatal("HelperStatus made a network call")
	return nil, nil
}

func localStatus(a *App) HelperStatusView {
	for _, h := range a.HelperStatus() {
		if h.Name == "Local models" {
			return h
		}
	}
	return HelperStatusView{}
}

func TestLocalHelperStatusStates(t *testing.T) {
	helper := localRowFor("eyes:4b", "helper")
	helper.LocalSize = 3e9

	a := localApp(t)
	d := noNetworkDeps(t, "intel")
	a.lo.rt = localollama.New(d)
	if s := localStatus(a); s.State != "unavailable" || !strings.Contains(s.Detail, "Apple Silicon") {
		t.Errorf("intel: %+v", s)
	}
	a = localApp(t)
	d = noNetworkDeps(t, "ok")
	a.lo.rt = localollama.New(d)
	if s := localStatus(a); s.State != "needs-setup" || !strings.Contains(s.Detail, "Add a model on this Mac") {
		t.Errorf("no models: %+v", s)
	}
	a = localApp(t, helper)
	a.lo.rt = localollama.New(d)
	if s := localStatus(a); s.State != "needs-setup" || !strings.Contains(s.Detail, "Install Ollama") {
		t.Errorf("model but no runtime: %+v", s)
	}
	apps := filepath.Join(t.TempDir(), "Applications")
	_ = os.MkdirAll(filepath.Join(apps, "Ollama.app"), 0o755)
	d.AppsRoots = []string{apps}
	a.lo.rt = localollama.New(d)
	if s := localStatus(a); s.State != "ready" || !strings.Contains(s.Detail, "eyes:4b") {
		t.Errorf("ready: %+v", s)
	}
}

func TestPrivateProfileResolvesWithLocalHelper(t *testing.T) {
	helper := localRowFor("eyes:4b", "helper")
	sess := config.Model{ID: "ollama-glm-5.3", Label: "glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3"}
	a := localApp(t, helper, sess)
	v := a.ProfileSummary("private", sess.ID)
	text := strings.Join(v.Lines, "\n")
	if strings.Contains(text, "needs setup") || !strings.Contains(text, "eyes:4b") {
		t.Fatalf("private profile summary:\n%s", text)
	}
}

func TestMemoryWarningAndQueueNote(t *testing.T) {
	sess := localRowFor("talk:30b", "session")
	sess.LocalSize, sess.LocalKVPerToken, sess.NumCtx = 18e9, 98304, 131072
	helper := localRowFor("eyes:12b", "helper")
	helper.LocalSize, helper.LocalKVPerToken, helper.NumCtx = 8e9, 40960, 8192
	a := localApp(t, sess, helper)
	a.cfg.Profiles = []config.Profile{{ID: "both", Name: "Both local", ImageText: config.WhereMac, PDF: config.WhereMac,
		ImageHelper: config.Helper{Provider: config.HelperLocal, Model: helper.ID}}}
	d := noNetworkDeps(t, "ok")
	a.lo.rt = localollama.New(d)
	a.lo.budget = func() int64 { return 30150672384 }
	v := a.ProfileSummary("both", sess.ID)
	if !strings.Contains(v.MemoryWarning, "talk:30b and eyes:12b together need") || !strings.Contains(v.MemoryWarning, "this Mac allows about 30.2 GB") {
		t.Fatalf("warning = %q", v.MemoryWarning)
	}
	if v.LocalQueueNote != "Runs one request at a time on this Mac: subagents and the image helper wait their turn." {
		t.Fatalf("queue note = %q", v.LocalQueueNote)
	}
	a.lo.budget = func() int64 { return 200e9 }
	if v := a.ProfileSummary("both", sess.ID); v.MemoryWarning != "" {
		t.Fatalf("fits but warned: %q", v.MemoryWarning)
	}
	d.Getenv = func(k string) string {
		if k == "OLLAMA_NUM_PARALLEL" {
			return "4"
		}
		return ""
	}
	a.lo.rt = localollama.New(d)
	if v := a.ProfileSummary("both", sess.ID); !strings.Contains(v.LocalQueueNote, "set to 4") {
		t.Fatalf("parallel note = %q", v.LocalQueueNote)
	}
	cloud := config.Model{ID: "ollama-glm", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm"}
	a.cfg.Models = append(a.cfg.Models, cloud)
	if v := a.ProfileSummary("both", cloud.ID); v.LocalQueueNote != "" {
		t.Fatalf("cloud session got a queue note: %q", v.LocalQueueNote)
	}
}
