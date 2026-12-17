//go:build !windows

package tmux

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// TestMain points every test in this package at a private tmux server. Tests
// that predate isolatedTmux (host_test.go) created and killed sessions on the
// user's real server; one stray kill-server there would end every session.
// The dir is under /tmp for the unix-socket path limit (see isolatedTmux).
func TestMain(m *testing.M) {
	// Idle mode: a window process whose environment ps can read. macOS hides
	// the environment of Apple's own binaries (sh, sleep), but not of claude.
	if os.Getenv("CMDR_TEST_IDLE") == "1" {
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("/tmp", "cmdr-tmux-main-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TMUX", "")
	os.Setenv("TMUX_TMPDIR", dir)
	code := m.Run()
	_ = tmuxCmd("kill-server").Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
