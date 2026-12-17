//go:build !windows

package localollama

import (
	"os"
	"path/filepath"
	"syscall"
)

// DiskFree is the free space where path will live, measured on its nearest
// existing parent (the models folder may not exist yet). 0 when unknown.
func DiskFree(path string) int64 {
	for p := path; ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			var st syscall.Statfs_t
			if syscall.Statfs(p, &st) != nil {
				return 0
			}
			return int64(st.Bavail) * int64(st.Bsize)
		}
		if filepath.Dir(p) == p {
			return 0
		}
	}
}
