//go:build !darwin

package main

// captureStderr is a no-op off macOS for now. Windows' GUI subsystem gives
// the process no usable stderr (redirecting needs SetStdHandle), and the
// Linux build is CI-only; add either when a crash there needs diagnosing.
func captureStderr() {}
