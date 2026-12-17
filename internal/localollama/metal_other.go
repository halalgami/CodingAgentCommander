//go:build !darwin || !cgo

package localollama

// Budget is unknown off macOS: the fit check then says "unknown".
func Budget() int64 { return 0 }
