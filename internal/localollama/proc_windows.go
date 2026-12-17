//go:build windows

package localollama

import (
	"os"
	"os/exec"
)

func setGroup(*exec.Cmd) {}

func terminateGroup(pid int) { killGroup(pid) }

func killGroup(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p != nil
}

// commandIs can't read another process's command line cheaply on Windows, so
// a stale pidfile is only removed, never acted on.
func commandIs(int, string) bool { return false }
