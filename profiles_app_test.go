package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/halalgami/CodingAgentCommander/internal/capability"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
	"github.com/zalando/go-keyring"
)

// profileApp is an App on a temp copy of example.config.toml, with a capture
// host, a ZEN_KEY so the routed kimi-k2.7-code is launchable, and no real proxy.
func profileApp(t *testing.T) (*App, *captureHost) {
	t.Helper()
	keyring.MockInit()
	_ = secrets.Set("ZEN_KEY", "zk")
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("COMMANDER_CONFIG", filepath.Join(dir, "config.toml"))
	b, err := os.ReadFile("example.config.toml")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	if err := a.loadConfigFrom(p); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	a.sessions = map[string]*sessionRec{}
	a.ledger.projectsRoot = t.TempDir()
	a.router = router.NewController(0) // never started: routerUp stands in
	a.routerUp = func() error { return nil }
	a.capInit(capability.NewService(capX{}, &capD{}))
	return a, ch
}

func TestRoutedLaunchSetsTagHeader(t *testing.T) {
	a, ch := profileApp(t)
	s, err := a.LaunchSession(t.TempDir(), "kimi-k2.7-code", false, "aws-only", false, true)
	if err != nil {
		t.Fatal(err)
	}
	env := ch.launched[0].Env
	tag := env["COMMANDER_TAG"]
	if tag == "" || env[launch.EnvCustomHeaders] != "X-Commander-Tag: "+tag {
		t.Errorf("env %v", env)
	}
	if s.Profile != "aws-only" {
		t.Errorf("SessionInfo.Profile = %q", s.Profile)
	}
	if got := a.capSession(tag); got == nil || got.Profile != "aws-only" || got.Model != "kimi-k2.7-code" {
		t.Errorf("registry %+v", got)
	}
	if r, _ := a.windows.Get(s.WindowID); r.Profile != "aws-only" {
		t.Errorf("winstate %+v", r)
	}
}

func TestNativeLaunchNoHeaderNoProfile(t *testing.T) {
	a, ch := profileApp(t)
	s, err := a.LaunchSession(t.TempDir(), "claude-opus-4-8", false, "aws-only", true, true)
	if err != nil {
		t.Fatal(err)
	}
	env := ch.launched[0].Env
	if _, ok := env[launch.EnvCustomHeaders]; ok || s.Profile != "" {
		t.Errorf("native got %v / %q", env, s.Profile)
	}
	if a.capSession(env["COMMANDER_TAG"]) != nil {
		t.Error("native session registered")
	}
}

func TestLaunchRememberBindsFolder(t *testing.T) {
	a, _ := profileApp(t)
	dir := t.TempDir()
	if _, err := a.LaunchSession(dir, "kimi-k2.7-code", false, "private", true, true); err != nil {
		t.Fatal(err)
	}
	if bound, last := a.folderProfile(dir); bound != "private" || last != "private" {
		t.Errorf("bound %q last %q", bound, last)
	}
	if got := a.LaunchProfile(dir, false); got != "private" {
		t.Errorf("LaunchProfile = %q", got)
	}
}

func TestLaunchEmptyProfileUsesFolderThenDefault(t *testing.T) {
	a, _ := profileApp(t)
	dir := t.TempDir()
	s, err := a.LaunchSession(dir, "kimi-k2.7-code", false, "", false, true)
	if err != nil || s.Profile != "ollama-first" {
		t.Fatalf("%q %v", s.Profile, err)
	}
	_ = a.setFolderProfile(dir, "aws-only")
	s, _ = a.LaunchSession(dir, "kimi-k2.7-code", false, "", false, true)
	if s.Profile != "aws-only" {
		t.Errorf("bound folder: %q", s.Profile)
	}
}

func TestResumePrefersLastProfile(t *testing.T) {
	a, _ := profileApp(t)
	dir := t.TempDir()
	_ = a.setFolderProfile(dir, "aws-only")
	if _, err := a.LaunchSession(dir, "kimi-k2.7-code", false, "private", false, true); err != nil {
		t.Fatal(err)
	}
	if got := a.LaunchProfile(dir, true); got != "private" {
		t.Errorf("resume: %q", got)
	}
	if got := a.LaunchProfile(dir, false); got != "aws-only" {
		t.Errorf("start: %q", got)
	}
	if got := a.LaunchProfile(t.TempDir(), true); got != "ollama-first" {
		t.Errorf("unknown folder: %q", got)
	}
}

func TestSwapKeepsProfile(t *testing.T) {
	a, ch := profileApp(t)
	s, err := a.LaunchSession(t.TempDir(), "kimi-k2.7-code", false, "aws-only", false, true)
	if err != nil {
		t.Fatal(err)
	}
	oldTag := ch.launched[0].Env["COMMANDER_TAG"]
	s2, err := a.SwapModel(s.WindowID, "glm-5.2", true)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Profile != "aws-only" {
		t.Errorf("swap profile %q", s2.Profile)
	}
	if a.capSession(oldTag) != nil {
		t.Error("old tag still registered after swap")
	}
}

func TestKillUnregisters(t *testing.T) {
	a, ch := profileApp(t)
	s, _ := a.LaunchSession(t.TempDir(), "kimi-k2.7-code", false, "aws-only", false, true)
	tag := ch.launched[0].Env["COMMANDER_TAG"]
	if err := a.KillSession(s.WindowID); err != nil {
		t.Fatal(err)
	}
	if a.capSession(tag) != nil {
		t.Error("killed session still registered")
	}
}

func TestEnvKeysIncludesCustomHeaders(t *testing.T) {
	if !strings.Contains(strings.Join(launch.EnvKeys(), ","), launch.EnvCustomHeaders) {
		t.Error(launch.EnvKeys())
	}
}

func TestSaveProfileRefusesBuiltIn(t *testing.T) {
	a, _ := profileApp(t)
	if err := a.SaveProfile(config.Profile{ID: "aws-only", Name: "Hijack"}); err == nil {
		t.Error("built-in overwritten")
	}
	if err := a.SaveProfile(config.Profile{Name: "Ollama Cloud first"}); err == nil {
		t.Error("duplicate name accepted")
	}
	if err := a.SaveProfile(config.Profile{Name: "  "}); err == nil {
		t.Error("empty name accepted")
	}
	if err := a.SaveProfile(config.Profile{Name: "My Team Work", AWSGuard: true}); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, v := range a.ListProfiles() {
		if v.Profile.ID == "my-team-work" && !v.BuiltIn {
			found = true
		}
	}
	if !found {
		t.Errorf("%+v", a.ListProfiles())
	}
	c, _ := config.Load(a.configPath)
	if len(c.Profiles) != 1 {
		t.Errorf("not persisted: %+v", c.Profiles)
	}
}

func TestDeleteProfileClearsBindingsAndDefault(t *testing.T) {
	a, _ := profileApp(t)
	if err := a.SaveProfile(config.Profile{ID: "mine", Name: "Mine"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDefaultProfile("mine"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_ = a.setFolderProfile(dir, "mine")
	var used []string
	for _, v := range a.ListProfiles() {
		if v.Profile.ID == "mine" {
			used = v.Folders
			if !v.Default {
				t.Error("default marker missing")
			}
		}
	}
	if len(used) != 1 {
		t.Errorf("folders %v", used)
	}
	if err := a.DeleteProfile("mine"); err != nil {
		t.Fatal(err)
	}
	if bound, _ := a.folderProfile(dir); bound != "" {
		t.Errorf("binding left: %q", bound)
	}
	if a.cfg.DefaultProfile != "" || a.LaunchProfile(dir, false) != "ollama-first" {
		t.Errorf("default %q", a.cfg.DefaultProfile)
	}
	if err := a.DeleteProfile("aws-only"); err == nil {
		t.Error("built-in deleted")
	}
	if err := a.SetDefaultProfile("nope"); err == nil {
		t.Error("unknown default accepted")
	}
}

func TestProfileSummaryNativeModel(t *testing.T) {
	a, _ := profileApp(t)
	if v := a.ProfileSummary("aws-only", "claude-opus-4-8"); !v.Native || len(v.Lines) != 0 {
		t.Errorf("%+v", v)
	}
	v := a.ProfileSummary("aws-only", "kimi-k2.7-code")
	if v.Native || len(v.Lines) == 0 || !strings.Contains(v.Mismatch, "runs on OpenCode Go") {
		t.Errorf("%+v", v)
	}
}

type failRT struct{ calls int }

func (f *failRT) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls++
	return nil, errors.New("no network allowed")
}

func TestHelperStatusNoNetwork(t *testing.T) {
	a, _ := profileApp(t)
	rt := &failRT{}
	old := http.DefaultTransport
	http.DefaultTransport = rt
	defer func() { http.DefaultTransport = old }()
	st := a.HelperStatus()
	if rt.calls != 0 {
		t.Errorf("HelperStatus made %d network calls", rt.calls)
	}
	names := map[string]string{}
	for _, h := range st {
		names[h.Name] = h.State
	}
	for _, n := range []string{"macOS OCR & PDF", "Ollama Cloud vision", "Bedrock vision", "Ollama search", "AgentCore search", "Local models"} {
		if _, ok := names[n]; !ok {
			t.Errorf("missing %q in %v", n, names)
		}
	}
	if names["Local models"] != "needs-setup" {
		t.Errorf("local: %v", names["Local models"])
	}
}

func TestListSessionsCarriesProfileAcrossRestart(t *testing.T) {
	a, ch := profileApp(t)
	a.windows = winstate.Open(filepath.Join(t.TempDir(), "windows.json"))
	_ = a.windows.Set("@7", winstate.Record{Model: "kimi-k2.7-code", Tag: "t7", Profile: "aws-only"})
	ch.windows = []tmux.WindowState{{ID: "@7", Name: "proj", Cwd: "/tmp/proj"}}
	got := a.ListSessions()
	if len(got) != 1 || got[0].Profile != "aws-only" || got[0].Model != "kimi-k2.7-code" {
		t.Errorf("%+v", got)
	}
}
