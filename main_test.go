package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestMain isolates the whole package test binary from the real user config.
// Several tests drive LaunchSession / EnableRemoteControl / SwapModel with a
// fake host, and LaunchSession records project-open history beside
// configPath() (projects.json). Without an isolated default, those tests would
// write — and could clobber — the real ~/.config/commander/{projects.json,
// config.toml}. Pointing COMMANDER_CONFIG at a throwaway temp dir for the test
// run keeps every test off the real config. Tests that need their own config
// still call t.Setenv("COMMANDER_CONFIG", ...), which overrides this default.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "commander-test-config")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("COMMANDER_CONFIG", filepath.Join(dir, "config.toml")); err != nil {
		panic(err)
	}
	// Commander state written by tests (capability-sessions.json) goes here.
	if err := os.Setenv("COMMANDER_STATE_DIR", filepath.Join(dir, "state")); err != nil {
		panic(err)
	}
	// And from the user's tmux server: reconcile reads a window's launch facts
	// from tmux (repairLostRecords), and test window ids like @1 exist on the
	// real server too. An empty private socket dir means no server at all.
	// Under /tmp for the unix-socket path limit.
	tdir, err := os.MkdirTemp("/tmp", "cmdr-main-tmux-")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMUX", "")
	os.Setenv("TMUX_TMPDIR", tdir)
	code := m.Run()
	_ = exec.Command("tmux", "kill-server").Run() // any server a test left behind
	_ = os.RemoveAll(tdir)
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
