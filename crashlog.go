package main

import (
	"os"
	"path/filepath"
)

// crashLogMax caps stderr.log before it is rotated to stderr.log.1.
const crashLogMax = 5 << 20

// crashLogPath is where a GUI launch's stderr goes: Go panics and fatal
// errors ("fatal error: concurrent map writes", deadlock reports), plus every
// log.Printf. A Finder/Dock launch otherwise sends stderr nowhere, so a crash
// left no trace.
func crashLogPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "stderr.log")
}

// openCrashLog opens p for appending (0600), first moving a log past max to
// p+".1" so one previous log survives the launch after a crash.
func openCrashLog(p string, max int64) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(p); err == nil && fi.Size() > max {
		_ = os.Rename(p, p+".1")
	}
	return os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
