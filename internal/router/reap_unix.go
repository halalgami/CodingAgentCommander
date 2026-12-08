//go:build !windows

package router

import "os/exec"

// reapStale kills the orphan with pkill. -f matches against the whole command
// line rather than just the process name, which is what lets the generated
// config path identify one specific litellm invocation.
// It reports whether anything matched (pkill exits 0 only then).
func reapStale(configPath string) bool {
	return exec.Command("pkill", "-f", configPath).Run() == nil
}
