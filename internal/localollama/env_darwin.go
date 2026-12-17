//go:build darwin

package localollama

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// sessionGetenv reads the GUI session's env (where Ollama.app gets its
// settings): `launchctl getenv`, falling back to this process's env.
func sessionGetenv(k string) string {
	if out, err := exec.Command("launchctl", "getenv", k).Output(); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			return v
		}
	}
	return os.Getenv(k)
}

func openApp(app string) error { return exec.Command("open", "-a", app).Run() }

func itoa(n int) string { return strconv.Itoa(n) }
