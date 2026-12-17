//go:build windows

package localollama

// DiskFree is unknown on Windows in Phase D (no managed installs there).
func DiskFree(string) int64 { return 0 }
