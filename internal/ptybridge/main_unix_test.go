//go:build !windows

package ptybridge

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// TestMain points every tmux call in this package's tests at a private
// server, so they can neither see nor disturb the user's real sessions. On a
// machine whose socket dir was purged, a test creating a session on the
// default path would start the "other server" the heal must not fight.
// Under /tmp for the unix-socket path limit.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("/tmp", "cmdr-ptybridge-tmux-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TMUX", "")
	os.Setenv("TMUX_TMPDIR", dir)
	code := m.Run()
	_ = exec.Command("tmux", "kill-server").Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
