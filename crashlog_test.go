package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenCrashLogAppendsAndRotates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "stderr.log")

	f, err := openCrashLog(p, 64)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("first launch\n")
	f.Close()

	f, _ = openCrashLog(p, 64)
	f.WriteString("second launch\n")
	f.Close()
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "first launch") || !strings.Contains(string(b), "second launch") {
		t.Fatalf("not appended: %q", b)
	}
	// Windows reports 0666 whatever was asked; there is no Unix mode to check.
	if fi, err := os.Stat(p); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}

	// Past the cap, the previous log is kept once as .1 and a fresh one starts,
	// so the crash that prompted a look is still there after one more launch.
	os.WriteFile(p, []byte(strings.Repeat("x", 100)), 0o600)
	f, _ = openCrashLog(p, 64)
	f.WriteString("after rotate\n")
	f.Close()
	if b, _ := os.ReadFile(p); string(b) != "after rotate\n" {
		t.Errorf("fresh log = %q", b)
	}
	if b, _ := os.ReadFile(p + ".1"); len(b) != 100 {
		t.Errorf("rotated log len = %d", len(b))
	}
}
