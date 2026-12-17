package deps

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// UntarGzTo extracts a gzipped tarball into dir (created). The archive is a
// pinned, checksum-verified release, but extraction is hardened anyway, at the
// point of use rather than by reasoning about upstream:
//   - no absolute names, no "..", nothing that resolves outside dir;
//   - regular files, directories and relative symlinks that stay inside dir
//     only (no hardlinks, devices or FIFOs);
//   - files are created exclusively (a duplicate or a pre-placed link fails)
//     with permissions masked to 0755: setuid, setgid and sticky are dropped;
//   - nothing is written through a symlink: every parent directory on the
//     way to an entry must be a real directory inside dir.
func UntarGzTo(r io.Reader, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := entryPath(root, h.Name)
		if err != nil {
			return err
		}
		if err := realParents(root, target); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(h.Mode)&0o755)
			if err != nil {
				return fmt.Errorf("extract %s: %w", h.Name, err)
			}
			_, cerr := io.Copy(f, io.LimitReader(tr, h.Size))
			if err := f.Close(); cerr == nil {
				cerr = err
			}
			if cerr != nil {
				return cerr
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(h.Linkname) {
				return fmt.Errorf("extract %s: absolute symlink %q refused", h.Name, h.Linkname)
			}
			resolved := filepath.Join(filepath.Dir(target), h.Linkname)
			if !inside(root, resolved) {
				return fmt.Errorf("extract %s: symlink %q points outside", h.Name, h.Linkname)
			}
			if err := os.Symlink(h.Linkname, target); err != nil {
				return fmt.Errorf("extract %s: %w", h.Name, err)
			}
		default:
			return fmt.Errorf("extract %s: entry type %q refused", h.Name, string(h.Typeflag))
		}
	}
}

func entryPath(root, name string) (string, error) {
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("extract: absolute or empty name %q refused", name)
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("extract: %q leaves the destination", name)
	}
	target := filepath.Join(root, clean)
	if !inside(root, target) {
		return "", fmt.Errorf("extract: %q leaves the destination", name)
	}
	return target, nil
}

func inside(root, p string) bool {
	rel, err := filepath.Rel(root, filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// realParents fails if any directory between root and target is a symlink.
func realParents(root, target string) error {
	rel, _ := filepath.Rel(root, filepath.Dir(target))
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return os.MkdirAll(filepath.Dir(target), 0o755)
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return fmt.Errorf("extract: %s is not a real directory", cur)
		}
	}
	return nil
}
