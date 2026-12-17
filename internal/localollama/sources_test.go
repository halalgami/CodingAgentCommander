package localollama

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/ollama"
)

func srcFor(t *testing.T, h http.HandlerFunc) Sources {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return Sources{HTTP: s.Client(), Registry: s.URL, HF: s.URL, HFRegistry: s.URL}
}

func TestLibraryCandidate(t *testing.T) {
	manifest, _ := os.ReadFile("testdata/manifest-library.json")
	var calls atomic.Int32
	src := srcFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/v2/library/moondream/manifests/latest" && strings.Contains(r.Header.Get("Accept"), "manifest.v2") {
			w.Write(manifest)
			return
		}
		w.WriteHeader(404)
	})
	c, err := src.LibraryCandidate(context.Background(), "moondream")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "moondream:latest" || !c.Vision || len(c.Layers) != 6 {
		t.Fatalf("candidate = %+v", c)
	}
	kinds := map[string]int64{}
	for _, l := range c.Layers {
		kinds[l.Kind] += l.Size
	}
	if kinds["model"] != 828661152 || kinds["projector"] != 909777984 || kinds["config"] != 562 {
		t.Fatalf("kinds = %v", kinds)
	}
	if !strings.HasSuffix(c.ModelURL(), "/v2/library/moondream/blobs/sha256:e554c6b9de016673fd2c732e0342967727e9659ca5f853a4947cc96263fa602b") {
		t.Fatalf("model url = %s", c.ModelURL())
	}
	if _, err := src.LibraryCandidate(context.Background(), "nope:1b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 err = %v", err)
	}
	before := calls.Load()
	for _, bad := range []string{"../etc", "Model Name", "a:b:c", "x?y", "a/../b"} {
		if _, err := src.LibraryCandidate(context.Background(), bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if calls.Load() != before {
		t.Fatal("a bad name reached the network")
	}
}

func TestHFSearch(t *testing.T) {
	src := srcFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/models" || r.URL.Query().Get("filter") != "gguf" || r.URL.Query().Get("search") != "qwen vl" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `[{"id":"o/a-GGUF","downloads":10,"lastModified":"2026-12-01T00:00:00.000Z","gated":false},{"id":"o/b-GGUF","downloads":5,"gated":"manual"}]`)
	})
	got, err := src.HFSearch(context.Background(), "qwen vl", 5)
	if err != nil || len(got) != 2 || got[0].ID != "o/a-GGUF" || got[0].Gated || !got[1].Gated || got[0].Updated.Year() != 2026 {
		t.Fatalf("got %+v %v", got, err)
	}
}

func hfServer(t *testing.T) Sources {
	manifest, _ := os.ReadFile("testdata/manifest-hf.json")
	return srcFor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/models/o/r-GGUF":
			fmt.Fprint(w, `{"id":"o/r-GGUF","downloads":42,"lastModified":"2026-11-30T00:00:00.000Z","gated":false,"cardData":{"license":"apache-2.0"},"gguf":{"context_length":32768}}`)
		case r.URL.Path == "/api/models/o/r-GGUF/tree/main" && r.URL.Query().Get("cursor") == "":
			if r.URL.Query().Get("recursive") != "true" {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Link", `<`+"http://"+r.Host+`/api/models/o/r-GGUF/tree/main?recursive=true&cursor=p2>; rel="next"`)
			fmt.Fprint(w, `[{"type":"file","path":"r-Q4_K_M.gguf","size":5027785568,"lfs":{"oid":"aa"}},{"type":"file","path":"r-UD-Q4_K_XL.gguf","size":5148699488},{"type":"file","path":"mmproj-F16.gguf","size":1159030336},{"type":"file","path":"README.md","size":9}]`)
		case r.URL.Path == "/api/models/o/r-GGUF/tree/main":
			fmt.Fprint(w, `[{"type":"file","path":"sub/r-IQ4_XS.gguf","size":4581288800},{"type":"file","path":"r-BF16-00001-of-00002.gguf","size":9000000000},{"type":"file","path":"r-BF16-00002-of-00002.gguf","size":7000000000}]`)
		case r.URL.Path == "/v2/o/r-GGUF/manifests/Q4_K_M":
			if r.Header.Get("User-Agent") == "" {
				w.WriteHeader(200) // the real server answers with an empty body (D-E12)
				return
			}
			w.Write(manifest)
		default:
			w.WriteHeader(404)
		}
	})
}

func TestHFCandidates(t *testing.T) {
	src := hfServer(t)
	for _, in := range []string{"o/r-GGUF", "https://huggingface.co/o/r-GGUF", "https://huggingface.co/o/r-GGUF/tree/main"} {
		cs, err := src.HFCandidates(context.Background(), in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		got := map[string]Candidate{}
		for _, c := range cs {
			got[c.Name] = c
		}
		for _, q := range []string{"Q4_K_M", "UD-Q4_K_XL", "IQ4_XS", "BF16"} {
			if _, ok := got["hf.co/o/r-GGUF:"+q]; !ok {
				t.Errorf("%s: missing quant %s in %v", in, q, cs)
			}
		}
		if c := got["hf.co/o/r-GGUF:BF16"]; !c.Split {
			t.Errorf("BF16 shards not marked split: %+v", c)
		}
		q := got["hf.co/o/r-GGUF:Q4_K_M"]
		if q.License != "apache-2.0" || q.Downloads != 42 || q.ContextLength != 32768 || !q.Vision || q.Split {
			t.Errorf("Q4_K_M = %+v", q)
		}
	}
	for _, bad := range []string{"../x", "o/r?x=1", "o", "https://evil.example/o/r", "o/r/../../x"} {
		if _, err := src.HFCandidates(context.Background(), bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestHFPinTakesLayersFromTheManifest(t *testing.T) {
	src := hfServer(t)
	cs, _ := src.HFCandidates(context.Background(), "o/r-GGUF")
	var q Candidate
	for _, c := range cs {
		if c.Name == "hf.co/o/r-GGUF:Q4_K_M" {
			q = c
		}
	}
	p, err := src.Pin(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Layers) != 3 || p.Layers[0].Kind != "config" || p.Layers[0].Digest != "sha256:5a0651b7beb1376fdf27e7ec6f31bfd997a61fffdf95853f11711428a6ad3709" {
		t.Fatalf("pinned layers = %+v", p.Layers)
	}
	if !p.Pinned {
		t.Fatal("not marked pinned")
	}
}

// gguf builds a GGUF v3 header: kvs in order, values typed by Go type.
func gguf(t *testing.T, kvs []any) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0))
	w(uint64(len(kvs) / 2))
	for i := 0; i < len(kvs); i += 2 {
		str(kvs[i].(string))
		switch v := kvs[i+1].(type) {
		case string:
			w(uint32(8))
			str(v)
		case uint32:
			w(uint32(4))
			w(v)
		case uint64:
			w(uint32(10))
			w(v)
		case []int32:
			w(uint32(9))
			w(uint32(5))
			w(uint64(len(v)))
			for _, x := range v {
				w(x)
			}
		case []string:
			w(uint32(9))
			w(uint32(8))
			w(uint64(len(v)))
			for _, x := range v {
				str(x)
			}
		default:
			t.Fatalf("type %T", v)
		}
	}
	return b.Bytes()
}

func rangeServer(t *testing.T, body []byte, honourRange bool) (string, *atomic.Int32) {
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if honourRange {
			var a, z int
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &a, &z)
			if z >= len(body) {
				z = len(body) - 1
			}
			w.WriteHeader(206)
			w.Write(body[a : z+1])
			return
		}
		w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s.URL, &n
}

func TestReadGGUFHeader(t *testing.T) {
	vocab := make([]string, 300000) // ~3 MiB+ before the arch keys
	for i := range vocab {
		vocab[i] = "tokentok"
	}
	body := gguf(t, []any{
		"general.architecture", "qwen3",
		"tokenizer.ggml.tokens", vocab,
		"qwen3.block_count", uint32(36),
		"qwen3.attention.head_count", uint32(32),
		"qwen3.attention.head_count_kv", uint32(8),
		"qwen3.attention.key_length", uint32(128),
		"qwen3.attention.value_length", uint32(128),
		"qwen3.embedding_length", uint32(4096),
		"qwen3.context_length", uint64(262144),
	})
	url, calls := rangeServer(t, append(body, make([]byte, 5<<20)...), true)
	src := Sources{HTTP: http.DefaultClient}
	a, err := src.ReadGGUFHeader(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if *a != (ollama.Arch{Blocks: 36, KVSum: 288, KeyLen: 128, ValLen: 128, CtxLen: 262144}) {
		t.Fatalf("arch = %+v", a)
	}
	if calls.Load() < 2 {
		t.Fatalf("expected a growing second read, got %d", calls.Load())
	}
	// Per-layer KV heads are summed; missing key_length defaults.
	hy := gguf(t, []any{"general.architecture", "h", "h.block_count", uint32(4),
		"h.attention.head_count_kv", []int32{8, 0, 8, 0}, "h.attention.head_count", uint32(16), "h.embedding_length", uint32(2048)})
	url2, _ := rangeServer(t, hy, false) // ignores Range: read only up to the limit
	b, err := src.ReadGGUFHeader(context.Background(), url2)
	if err != nil || b.KVSum != 16 || b.KeyLen != 128 || b.ValLen != 128 {
		t.Fatalf("hybrid = %+v %v", b, err)
	}
	if _, err := src.ReadGGUFHeader(context.Background(), mustServe(t, []byte("NOTAGGUF0000000000000000"))); err == nil {
		t.Fatal("bad magic accepted")
	}
	huge := gguf(t, []any{"tokenizer.ggml.tokens", make([]string, 5000000), "general.architecture", "x"})
	url3, _ := rangeServer(t, huge, true)
	if _, err := src.ReadGGUFHeader(context.Background(), url3); !errors.Is(err, ErrHeaderTooLarge) {
		t.Fatalf("huge header err = %v", err)
	}
}

func mustServe(t *testing.T, b []byte) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	t.Cleanup(s.Close)
	return s.URL
}

const GiB = int64(1 << 30)

func TestEstimateExactNumbers(t *testing.T) {
	kv := int64(32768) * 36 * 8 * 256 * 2
	if kv != 4831838208 {
		t.Fatalf("arithmetic check: %d", kv)
	}
	c := Candidate{Layers: []Layer{{Kind: "config", Size: 475}, {Kind: "model", Size: 5027785568}, {Kind: "projector", Size: 1159030336}}}
	a := &ollama.Arch{Blocks: 36, KVSum: 36 * 8, KeyLen: 128, ValLen: 128, CtxLen: 131072}
	budget := int64(30150672384)
	f := Estimate(c, a, budget, 100*GiB, "ok", 32768)
	if f.KV != 4831838208 {
		t.Fatalf("KV = %d", f.KV)
	}
	want := int64(5027785568) + 1159030336 + 4831838208 + GiB + GiB
	if f.Need != want || !f.Fits || !f.Known {
		t.Fatalf("need = %d want %d fits=%v", f.Need, want, f.Fits)
	}
	if f.DiskNeed != 5027785568+1159030336+475+2*GiB || !f.DiskOK {
		t.Fatalf("disk = %d", f.DiskNeed)
	}
	var toks []int
	for _, ch := range f.Contexts {
		toks = append(toks, ch.Tokens)
	}
	if fmt.Sprint(toks) != "[8192 16384 32768 65536 131072]" {
		t.Fatalf("contexts = %v", toks)
	}
	if DefaultContext(f, true) != 131072 && DefaultContext(f, true) != 65536 {
		t.Fatalf("session default = %d", DefaultContext(f, true))
	}
	if DefaultContext(f, false) != 8192 {
		t.Fatalf("helper default = %d", DefaultContext(f, false))
	}
	// Contexts above the trained length are not offered.
	short := *a
	short.CtxLen = 16384
	if f2 := Estimate(c, &short, budget, 100*GiB, "ok", 8192); len(f2.Contexts) != 2 || DefaultContext(f2, true) != 0 {
		t.Fatalf("short ctx = %+v default %d", f2.Contexts, DefaultContext(f2, true))
	}
	// Session minimum is 65,536: a model that only fits 32K can't be a session model.
	tight := Estimate(c, a, 5027785568+1159030336+2*GiB+int64(32768)*36*8*256*2+1, 100*GiB, "ok", 32768)
	if DefaultContext(tight, true) != 0 {
		t.Fatalf("tight session default = %d", DefaultContext(tight, true))
	}
	tiny := *a
	tiny.CtxLen = 2048
	if f5 := Estimate(c, &tiny, budget, 100*GiB, "ok", 2048); len(f5.Contexts) != 1 || f5.Contexts[0].Tokens != 2048 {
		t.Fatalf("a 2,048-token model offers %+v", f5.Contexts)
	}
	if Estimate(c, a, budget, GiB, "ok", 8192).DiskOK {
		t.Fatal("disk check passed with 1 GiB free")
	}
	if f3 := Estimate(c, a, budget, 100*GiB, "intel", 8192); f3.Fits {
		t.Fatal("intel fits")
	}
	if f4 := Estimate(c, nil, budget, 100*GiB, "ok", 8192); f4.Known || f4.Fits {
		t.Fatalf("unknown arch = %+v", f4)
	}
	need, b2, ok := JointFit(Estimate(c, a, budget, 100*GiB, "ok", 131072), Estimate(c, a, budget, 100*GiB, "ok", 8192))
	if ok || b2 != budget || need <= budget {
		t.Fatalf("joint = %d %d %v", need, b2, ok)
	}
}

var _ = time.Now

// Review: a uint8 value must come back as itself, not 0.
func TestGGUFUint8Value(t *testing.T) {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0))
	w(uint64(5))
	str("general.architecture")
	w(uint32(8))
	str("x")
	str("x.block_count")
	w(uint32(0)) // uint8
	w(uint8(7))
	str("x.attention.head_count_kv")
	w(uint32(0))
	w(uint8(2))
	str("x.attention.key_length")
	w(uint32(4))
	w(uint32(64))
	str("x.attention.value_length")
	w(uint32(4))
	w(uint32(64))
	a, err := parseGGUF(b.Bytes())
	if err != nil || a.Blocks != 7 || a.KVSum != 14 {
		t.Fatalf("arch = %+v %v", a, err)
	}
}

// D-E14: a model whose metadata doesn't report its KV heads (qwen3.5:9b's
// MLX format) has an unknown fit, not a zero-KV one.
func TestArchWithoutKVIsUnknown(t *testing.T) {
	a := ollama.ArchFromKV(func(k string) (any, bool) {
		m := map[string]any{"general.architecture": "q", "q.block_count": float64(32), "q.context_length": float64(262144)}
		v, ok := m[k]
		return v, ok
	})
	if a != nil {
		t.Fatalf("arch = %+v, want nil (unknown)", a)
	}
}

// Task 16: only models measured on a real Mac are recommended (D-E13), and
// only where they fit the budget.
func TestRecommendedFiltersByBudget(t *testing.T) {
	names := func(rs []Rec) string {
		var n []string
		for _, r := range rs {
			n = append(n, r.Name+"/"+r.Role)
		}
		return strings.Join(n, ",")
	}
	if got := names(Recommended(30150672384, "ok")); got != "gemma3:4b/helper,qwen3.5:9b/session" {
		t.Errorf("36 GB Mac: %s", got)
	}
	if got := names(Recommended(10_000_000_000, "ok")); got != "gemma3:4b/helper" {
		t.Errorf("a ~10 GB budget: %s", got)
	}
	if got := Recommended(30150672384, "intel"); len(got) != 0 {
		t.Errorf("intel: %v", got)
	}
	for _, r := range Recommended(1<<45, "ok") {
		if r.Why == "" || r.MinRAM <= 0 {
			t.Errorf("incomplete entry %+v", r)
		}
	}
}
