package localollama

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Review 2026-12-15 (security): a header whose head-count array claims more
// entries than any real model has layers is refused before it is read, so a
// hostile GGUF can't make the app build a huge slice.
func TestGGUFRefusesHugeHeadCountArray(t *testing.T) {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0))
	w(uint64(2))
	str("general.architecture")
	w(uint32(8))
	str("x")
	str("x.attention.head_count")
	w(uint32(9)) // array
	w(uint32(4)) // of uint32
	w(uint64(5000))
	for i := 0; i < 5000; i++ {
		w(uint32(32))
	}
	_, err := parseGGUF(b.Bytes())
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v", err)
	}
}

// Review (performance): a runtime install must not hold up starting Ollama
// for a session or a check while it downloads.
func TestInstallDownloadDoesNotBlockEnsure(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.40.21")
	d.Ports = []int{port}
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(func() { close(release); slow.Close() })
	d.Pin = Pin{Version: "0.40.22", URL: slow.URL, SHA256: strings.Repeat("0", 64), Size: 10}
	r := New(d)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.Install(ctx, func(Progress) {}) }()
	time.Sleep(200 * time.Millisecond) // the download is now waiting
	got := make(chan error, 1)
	go func() { _, err := r.Ensure(context.Background(), false); got <- err }()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Ensure waited for the runtime download")
	}
}

// Review (performance): once Ollama is known to answer, Ensure checks just
// that address; it doesn't redo the full probe (env, ports, network dials).
func TestEnsureFastPathSkipsFullProbe(t *testing.T) {
	d := testDeps(t)
	port, _ := fakeOllama(t, "0.40.21")
	d.Ports = []int{port}
	var probes atomic.Int32
	d.Interfaces = func() ([]Iface, error) { probes.Add(1); return nil, nil }
	r := New(d)
	for i := 0; i < 3; i++ {
		if _, err := r.Ensure(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if n := probes.Load(); n != 1 {
		t.Fatalf("full probes = %d, want 1", n)
	}
}

// Review (performance): a header bigger than the first read fetches only the
// bytes it hasn't got yet, never the start again.
func TestGGUFHeaderReadsEachByteOnce(t *testing.T) {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0))
	w(uint64(7))
	str("general.architecture")
	w(uint32(8))
	str("x")
	str("tokenizer.ggml.tokens") // ~5 MiB of strings: past the first read
	w(uint32(9))
	w(uint32(8))
	w(uint64(80000))
	tok := strings.Repeat("t", 60)
	for i := 0; i < 80000; i++ {
		str(tok)
	}
	for _, kv := range []struct {
		k string
		v uint32
	}{{"x.block_count", 24}, {"x.attention.head_count", 32}, {"x.attention.head_count_kv", 8}, {"x.embedding_length", 4096}, {"x.context_length", 8192}} {
		str(kv.k)
		w(uint32(4))
		w(kv.v)
	}
	body := b.Bytes()
	var mu sync.Mutex
	served := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var from, to int
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
		if to >= len(body) {
			to = len(body) - 1
		}
		if from > to {
			rw.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		mu.Lock()
		served += to - from + 1
		mu.Unlock()
		rw.Header().Set("Content-Length", strconv.Itoa(to-from+1))
		rw.WriteHeader(http.StatusPartialContent)
		rw.Write(body[from : to+1])
	}))
	t.Cleanup(srv.Close)
	s := Sources{HTTP: srv.Client()}
	a, err := s.ReadGGUFHeader(context.Background(), srv.URL)
	if err != nil || a == nil {
		t.Fatalf("arch = %+v, %v", a, err)
	}
	if served > len(body) {
		t.Fatalf("served %d bytes for a %d-byte file: re-read the start", served, len(body))
	}
}
