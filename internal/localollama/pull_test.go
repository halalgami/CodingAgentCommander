package localollama

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDaemon struct {
	mu      sync.Mutex
	stream  []string // NDJSON lines
	delay   time.Duration
	tags    []string
	deleted []string
	pulled  []string
	block   chan struct{}
}

func (f *fakeDaemon) server(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			f.mu.Lock()
			var ms []string
			for _, n := range f.tags {
				ms = append(ms, fmt.Sprintf(`{"name":%q}`, n))
			}
			f.mu.Unlock()
			fmt.Fprintf(w, `{"models":[%s]}`, strings.Join(ms, ","))
		case "/api/pull":
			var body struct{ Model string }
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.pulled = append(f.pulled, body.Model)
			f.mu.Unlock()
			fl := w.(http.Flusher)
			for _, l := range f.stream {
				if f.block != nil && strings.Contains(l, `"completed"`) {
					select {
					case <-f.block:
					case <-r.Context().Done():
						return
					}
				}
				fmt.Fprintln(w, l)
				fl.Flush()
				if f.delay > 0 {
					time.Sleep(f.delay)
				}
			}
		case "/api/delete":
			var body struct{ Model string }
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.deleted = append(f.deleted, body.Model)
			f.mu.Unlock()
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func fixtureLines(t *testing.T, name string) []string {
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

func libraryCandidate(t *testing.T) Candidate {
	m, _ := os.ReadFile("testdata/manifest-library.json")
	var man manifest
	json.Unmarshal(m, &man)
	return Candidate{Name: "moondream:latest", Pinned: true, Layers: man.layers("")}
}

func hfCandidate(t *testing.T) Candidate {
	m, _ := os.ReadFile("testdata/manifest-hf.json")
	var man manifest
	json.Unmarshal(m, &man)
	return Candidate{Name: "hf.co/o/r:Q8_0", Pinned: true, Layers: man.layers("")}
}

func TestPullReplaysRealStreams(t *testing.T) {
	for _, tc := range []struct {
		fixture string
		c       Candidate
	}{{"pull-library.ndjson", libraryCandidate(t)}, {"pull-hf.ndjson", hfCandidate(t)}} {
		d := &fakeDaemon{stream: fixtureLines(t, tc.fixture), delay: time.Millisecond}
		base := d.server(t)
		var events []PullProgress
		start := time.Now()
		if _, err := Pull(context.Background(), http.DefaultClient, base, tc.c, func(p PullProgress) { events = append(events, p) }); err != nil {
			t.Fatalf("%s: %v", tc.fixture, err)
		}
		elapsed := time.Since(start)
		if max := int(elapsed/(250*time.Millisecond)) + 2; len(events) > max {
			t.Errorf("%s: %d events in %v, want at most %d (4/s)", tc.fixture, len(events), elapsed, max)
		}
		last := events[len(events)-1]
		if last.Status != "success" || last.Done != tc.c.Size() {
			t.Errorf("%s: last = %+v (size %d)", tc.fixture, last, tc.c.Size())
		}
		if len(d.deleted) != 0 {
			t.Errorf("%s: deleted %v", tc.fixture, d.deleted)
		}
	}
}

func TestPullUnexpectedDigestDeletesOnlyNewModels(t *testing.T) {
	lines := fixtureLines(t, "pull-hf.ndjson")
	bad := append([]string{lines[0], `{"status":"pulling deadbeef","digest":"sha256:` + strings.Repeat("de", 32) + `","total":10,"completed":10}`}, lines[1:]...)
	d := &fakeDaemon{stream: bad}
	base := d.server(t)
	_, err := Pull(context.Background(), http.DefaultClient, base, hfCandidate(t), nil)
	if !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("err = %v", err)
	}
	if len(d.deleted) != 1 || d.deleted[0] != "hf.co/o/r:Q8_0" {
		t.Fatalf("deleted = %v", d.deleted)
	}
	// The same failure on a model the user already had deletes nothing.
	d2 := &fakeDaemon{stream: bad, tags: []string{"hf.co/o/r:Q8_0"}}
	if _, err := Pull(context.Background(), http.DefaultClient, d2.server(t), hfCandidate(t), nil); !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("err = %v", err)
	}
	if len(d2.deleted) != 0 {
		t.Fatalf("deleted a model that existed before: %v", d2.deleted)
	}
}

func TestPullNeedsVerifying(t *testing.T) {
	var lines []string
	for _, l := range fixtureLines(t, "pull-hf.ndjson") {
		if !strings.Contains(l, "verifying") {
			lines = append(lines, l)
		}
	}
	d := &fakeDaemon{stream: lines}
	if _, err := Pull(context.Background(), http.DefaultClient, d.server(t), hfCandidate(t), nil); !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("err = %v", err)
	}
}

func TestPullStreamError(t *testing.T) {
	d := &fakeDaemon{stream: []string{`{"status":"pulling manifest"}`, `{"error":"pull model manifest: file does not exist"}`}}
	_, err := Pull(context.Background(), http.DefaultClient, d.server(t), hfCandidate(t), nil)
	if err == nil || err.Error() != "pull model manifest: file does not exist" {
		t.Fatalf("err = %v", err)
	}
	if len(d.deleted) != 0 {
		t.Fatal("an Ollama error must not trigger a delete")
	}
}

func TestPullCancelKeepsPartial(t *testing.T) {
	d := &fakeDaemon{stream: fixtureLines(t, "pull-library.ndjson"), block: make(chan struct{})}
	base := d.server(t)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := Pull(ctx, http.DefaultClient, base, libraryCandidate(t), nil); errc <- err }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(d.deleted) != 0 {
		t.Fatal("cancel deleted the partial download")
	}
}

func TestETA(t *testing.T) {
	r := newRate(time.Unix(0, 0))
	r.add(time.Unix(1, 0), 100)
	r.add(time.Unix(2, 0), 200)
	if bps := r.bytesPerSec(); bps < 99 || bps > 101 {
		t.Fatalf("bps = %v", bps)
	}
	if eta := r.eta(200, 1200); eta != 10*time.Second {
		t.Fatalf("eta = %v", eta)
	}
	// Older than 10 s falls out of the window.
	r.add(time.Unix(20, 0), 300)
	if bps := r.bytesPerSec(); bps > 101 {
		t.Fatalf("stale samples kept: %v", bps)
	}
}

// D-E14: newer models come in Ollama's per-tensor format. Its stream reports
// one pseudo digest ("sha256:model") and no verification step; Commander
// can't see that manifest in advance, so it relies on Ollama's own per-file
// checks and says so (pinned=false).
func TestPullPerTensorFormatIsOllamaVerified(t *testing.T) {
	d := &fakeDaemon{stream: []string{
		`{"status":"pulling manifest"}`,
		`{"status":"pulling model","digest":"sha256:model","total":7639229431,"completed":3000000000}`,
		`{"status":"pulling model","digest":"sha256:model","total":7639229431,"completed":7639229431}`,
		`{"status":"writing manifest"}`,
		`{"status":"success"}`,
	}}
	pinned, err := Pull(context.Background(), http.DefaultClient, d.server(t), libraryCandidate(t), nil)
	if err != nil || pinned {
		t.Fatalf("pinned=%v err=%v", pinned, err)
	}
	if len(d.deleted) != 0 {
		t.Fatal("deleted an Ollama-verified pull")
	}
	// A real sha256 that isn't in the pinned manifest is still a mismatch.
	bad := &fakeDaemon{stream: []string{
		`{"status":"pulling manifest"}`,
		`{"status":"pulling 1234","digest":"sha256:` + strings.Repeat("ab", 32) + `","total":10,"completed":10}`,
		`{"status":"verifying sha256 digest"}`, `{"status":"success"}`,
	}}
	if _, err := Pull(context.Background(), http.DefaultClient, bad.server(t), libraryCandidate(t), nil); !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("unknown real digest: %v", err)
	}
}

// Security review: the per-tensor path fails closed.
func TestPerTensorPathFailsClosed(t *testing.T) {
	c := libraryCandidate(t)
	realIn := c.Layers[1].Digest // a pinned, real digest
	cases := map[string][]string{
		"odd non-hex digest": {`{"status":"pulling manifest"}`, `{"status":"pulling x","digest":"sha256:XYZ","total":1,"completed":1}`, `{"status":"success"}`},
		"other pseudo name":  {`{"status":"pulling manifest"}`, `{"status":"pulling x","digest":"sha256:weights","total":1,"completed":1}`, `{"status":"success"}`},
		"mixed real + pseudo, no verify": {`{"status":"pulling manifest"}`,
			`{"status":"pulling a","digest":"` + realIn + `","total":1,"completed":1}`,
			`{"status":"pulling model","digest":"sha256:model","total":1,"completed":1}`, `{"status":"success"}`},
	}
	for name, lines := range cases {
		d := &fakeDaemon{stream: lines}
		if _, err := Pull(context.Background(), http.DefaultClient, d.server(t), c, nil); !errors.Is(err, ErrManifestChanged) {
			t.Errorf("%s: err = %v, want ErrManifestChanged", name, err)
		}
	}
	// Upper-case hex of a pinned digest is the same digest.
	up := &fakeDaemon{stream: []string{`{"status":"pulling manifest"}`,
		`{"status":"pulling a","digest":"sha256:` + strings.ToUpper(strings.TrimPrefix(realIn, "sha256:")) + `","total":1,"completed":1}`,
		`{"status":"verifying sha256 digest"}`, `{"status":"success"}`}}
	if pinned, err := Pull(context.Background(), http.DefaultClient, up.server(t), c, nil); err != nil || !pinned {
		t.Errorf("upper-case pinned digest: pinned=%v err=%v", pinned, err)
	}
}
