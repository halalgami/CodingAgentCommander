package deps

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serve(t *testing.T, body []byte) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(s.Close)
	return s
}

func shaOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestDownloadVerifiedOK(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 3<<20)
	s := serve(t, body)
	dst := filepath.Join(t.TempDir(), "f")
	var last int64
	calls := 0
	err := DownloadVerified(context.Background(), s.Client(), s.URL, dst, shaOf(body), int64(len(body)),
		func(done, total int64) { last = done; calls++ }, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if last != int64(len(body)) || calls == 0 {
		t.Errorf("progress last=%d calls=%d", last, calls)
	}
}

func TestDownloadVerifiedMismatch(t *testing.T) {
	s := serve(t, []byte("tampered"))
	dst := filepath.Join(t.TempDir(), "f")
	err := DownloadVerified(context.Background(), s.Client(), s.URL, dst, shaOf([]byte("original")), 8, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(dst); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("a file that failed its checksum was left behind")
	}
}

func TestDownloadVerifiedOversize(t *testing.T) {
	body := bytes.Repeat([]byte("y"), 2048)
	s := serve(t, body)
	err := DownloadVerified(context.Background(), s.Client(), s.URL, filepath.Join(t.TempDir(), "f"), shaOf(body), 1024, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v", err)
	}
}

func TestDownloadVerifiedCancel(t *testing.T) {
	block := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-block
	}))
	defer s.Close()
	defer close(block)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- DownloadVerified(ctx, s.Client(), s.URL, filepath.Join(t.TempDir(), "f"), shaOf([]byte("x")), 1<<20, nil, nil)
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

type entry struct {
	name, link string
	typ        byte
	mode       int64
	body       string
}

func tgz(t *testing.T, entries ...entry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Linkname: e.link, Typeflag: e.typ, Mode: e.mode, Size: int64(len(e.body))}
		if e.typ != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestUntarGzToShapeOfOllamaTarball(t *testing.T) {
	// D-E12: plain files (0644/0755), relative dylib symlinks, a binary at the root.
	dir := filepath.Join(t.TempDir(), "out")
	err := UntarGzTo(bytes.NewReader(tgz(t,
		entry{name: "ollama", typ: tar.TypeReg, mode: 0o755, body: "bin"},
		entry{name: "libggml.1.2.0.dylib", typ: tar.TypeReg, mode: 0o644, body: "lib"},
		entry{name: "libggml.1.dylib", typ: tar.TypeSymlink, link: "libggml.1.2.0.dylib"},
		entry{name: "lib/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "lib/x.metal", typ: tar.TypeReg, mode: 0o644, body: "m"},
	)), dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "ollama")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("binary: %v %v", fi, err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "libggml.1.dylib")); err != nil || target != "libggml.1.2.0.dylib" {
		t.Errorf("symlink: %q %v", target, err)
	}
}

func TestUntarGzToRefusesEscapes(t *testing.T) {
	cases := map[string][]entry{
		"dotdot":   {{name: "../x", typ: tar.TypeReg, mode: 0o644, body: "x"}},
		"absolute": {{name: "/tmp/abs-x", typ: tar.TypeReg, mode: 0o644, body: "x"}},
		"hardlink": {{name: "a", typ: tar.TypeReg, mode: 0o644, body: "x"}, {name: "b", typ: tar.TypeLink, link: "a"}},
		"device":   {{name: "dev", typ: tar.TypeChar}},
		"fifo":     {{name: "p", typ: tar.TypeFifo}},
		"symlink-escape-then-write": {
			{name: "esc", typ: tar.TypeSymlink, link: "../.."},
			{name: "esc/pwned", typ: tar.TypeReg, mode: 0o644, body: "x"},
		},
		"absolute-symlink": {{name: "abs", typ: tar.TypeSymlink, link: "/etc"}},
		"duplicate":        {{name: "d", typ: tar.TypeReg, mode: 0o644, body: "1"}, {name: "d", typ: tar.TypeReg, mode: 0o644, body: "2"}},
	}
	for name, es := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "out")
			if err := UntarGzTo(bytes.NewReader(tgz(t, es...)), dir); err == nil {
				t.Fatal("accepted")
			}
			if _, err := os.Stat(filepath.Join(root, "pwned")); err == nil {
				t.Fatal("wrote outside the destination")
			}
		})
	}
}

func TestUntarGzToDropsSetuid(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := UntarGzTo(bytes.NewReader(tgz(t, entry{name: "s", typ: tar.TypeReg, mode: 0o4755, body: "x"})), dir); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(dir, "s"))
	if fi.Mode()&os.ModeSetuid != 0 || fi.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v", fi.Mode())
	}
}
