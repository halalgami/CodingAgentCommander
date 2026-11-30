//go:build darwin

package main

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// stderrIsTerminal: `wails dev` and a terminal launch keep their stderr. A
// real isatty (termios ioctl), not "is a character device": a Finder launch
// gets /dev/null, which is a character device too.
func stderrIsTerminal() bool {
	_, err := unix.IoctlGetTermios(2, unix.TIOCGETA)
	return err == nil
}

// captureStderr points fd 2 at the crash log when Commander was launched
// without a terminal, so the Go runtime's own crash output lands there.
// Best-effort: any failure leaves stderr as it was.
func captureStderr() {
	if stderrIsTerminal() {
		return
	}
	f, err := openCrashLog(crashLogPath(), crashLogMax)
	if err != nil {
		return
	}
	if unix.Dup2(int(f.Fd()), 2) != nil {
		f.Close()
		return
	}
	fmt.Fprintf(os.Stderr, "\n%s launch pid %d %s %s\n", time.Now().Format(time.RFC3339), os.Getpid(), appVersion, appCommit)
}
