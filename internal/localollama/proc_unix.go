//go:build !windows

package localollama

import (
	"os/exec"
	"strings"
	"syscall"
)

func setGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func terminateGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// commandIs reports whether pid is still `exe serve`.
func commandIs(pid int, exe string) bool {
	out, err := exec.Command("ps", "-o", "command=", "-p", itoa(pid)).Output()
	if err != nil {
		return false
	}
	cmd := strings.TrimSpace(string(out))
	return strings.HasPrefix(cmd, exe) && strings.HasSuffix(cmd, " serve")
}
