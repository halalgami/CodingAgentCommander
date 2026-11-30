//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A real panic, in a child launched without a terminal (as Finder launches
// the app), must end up in stderr.log with its stack.
func TestCaptureStderrRecordsAPanic(t *testing.T) {
	if os.Getenv("COMMANDER_CRASH_CHILD") == "1" {
		captureStderr()
		panic("crash-log-probe")
	}
	home := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCaptureStderrRecordsAPanic$")
	cmd.Env = append(os.Environ(), "COMMANDER_CRASH_CHILD=1", "HOME="+home)
	cmd.Stderr, _ = os.Open(os.DevNull) // not a terminal
	_ = cmd.Run()

	b, err := os.ReadFile(filepath.Join(home, ".local", "state", "commander", "stderr.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"launch pid", "panic: crash-log-probe", "TestCaptureStderrRecordsAPanic"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("stderr.log missing %q:\n%s", want, b)
		}
	}
}
