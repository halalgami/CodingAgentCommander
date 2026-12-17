package capability

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/extract"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
)

type fakeX struct {
	mu        sync.Mutex
	ocr       map[string]string // decoded data -> text
	pdf       extract.Result
	pdfErr    error
	ocrCalls  int
	flatCalls int
	pdfCalls  int
}

func (f *fakeX) OCRImage(b []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ocrCalls++
	return f.ocr[string(b)], nil
}
func (f *fakeX) Flatten(b []byte) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flatCalls++
	if strings.HasPrefix(string(b), "clear") {
		return []byte("FLAT:" + string(b)), true, nil
	}
	return nil, false, nil
}
func (f *fakeX) PDFText(b []byte, max int) (extract.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pdfCalls++
	return f.pdf, f.pdfErr
}

type fakeD struct {
	mu    sync.Mutex
	text  string
	err   error
	calls []string // helper ids
}

func (f *fakeD) Describe(_ context.Context, h config.Model, mt, data string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, h.ID)
	return f.text, f.err
}

var (
	ergo  = config.Model{ID: "bedrock-us-amazon-ergo-1-0", Label: "Bedrock · Ergo", Provider: config.ProviderBedrock, Upstream: "bedrock/converse/us.amazon.ergo-1.0"}
	bclau = config.Model{ID: "bedrock-claude", Label: "Bedrock · Claude", Provider: config.ProviderBedrock, Upstream: "bedrock/us.anthropic.claude-sonnet-5-5"}
	glm   = config.Model{ID: "ollama-glm-5.3", Label: "Ollama · glm-5.3", Provider: config.ProviderOllama, Upstream: "ollama_chat/glm-5.3"}
	kimi  = config.Model{ID: "ollama-kimi-k3", Label: "Ollama · kimi-k3", Provider: config.ProviderOllama, Upstream: "ollama_chat/kimi-k3", Capabilities: []string{"vision", "tools"}}
	cat   = []config.Model{ergo, bclau, glm, kimi}
)

func prof(id string) config.Profile { return profile.Resolve(config.Config{}, id) }

func img(s string) Block {
	return Block{Kind: "image", MediaType: "image/png", SourceType: "base64", Data: base64.StdEncoding.EncodeToString([]byte(s))}
}
func pdf(s string) Block {
	return Block{Kind: "document", MediaType: "application/pdf", SourceType: "base64", Data: base64.StdEncoding.EncodeToString([]byte(s))}
}

const longText = "def main():\n    print('the build failed at step four of nine')"

func TestRewriteKeepsNativeVision(t *testing.T) {
	s := NewService(&fakeX{}, &fakeD{})
	r, _ := s.Rewrite(context.Background(), profile.Effect(prof("ollama-first"), kimi, cat), []Block{img("x")})
	if !r[0].Keep {
		t.Errorf("%+v", r)
	}
}

func TestRewriteKeepsPDFForBedrockClaude(t *testing.T) {
	s := NewService(&fakeX{}, &fakeD{})
	r, _ := s.Rewrite(context.Background(), profile.Effect(prof("aws-only"), bclau, cat), []Block{pdf("x"), img("y")})
	if !r[0].Keep || !r[1].Keep {
		t.Errorf("%+v", r)
	}
}

func TestRewritePDFOff(t *testing.T) {
	p := prof("ollama-first")
	p.ID, p.Name, p.PDF = "mine", "Mine", config.WhereOff
	x := &fakeX{}
	r, _ := NewService(x, &fakeD{}).Rewrite(context.Background(), profile.Effect(p, glm, cat), []Block{pdf("x")})
	if r[0].Keep || r[0].Text != "[PDF not read: PDF reading is off in profile Mine]" || x.pdfCalls != 0 {
		t.Errorf("%+v calls %d", r, x.pdfCalls)
	}
}

func TestRewritePDFText(t *testing.T) {
	x := &fakeX{pdf: extract.Result{Text: "hello pdf", Pages: 3, OCRPages: 1, Truncated: true}}
	r, _ := NewService(x, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{pdf("x")})
	want := "[PDF text extracted on this Mac — 3 pages, 1 by OCR, truncated at 200,000 characters]\nhello pdf"
	if r[0].Text != want {
		t.Errorf("got  %q\nwant %q", r[0].Text, want)
	}
	x2 := &fakeX{pdf: extract.Result{Text: "one", Pages: 1}}
	r, _ = NewService(x2, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{pdf("y")})
	if r[0].Text != "[PDF text extracted on this Mac — 1 page]\none" {
		t.Errorf("%q", r[0].Text)
	}
}

func TestRewritePDFError(t *testing.T) {
	x := &fakeX{pdfErr: errors.New("bad")}
	r, _ := NewService(x, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{pdf("x")})
	if r[0].Text != "[PDF not read: the text couldn't be extracted on this Mac]" {
		t.Errorf("%q", r[0].Text)
	}
}

func TestRewriteNonPDFDocument(t *testing.T) {
	b := pdf("x")
	b.MediaType = "text/csv"
	r, _ := NewService(&fakeX{}, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{b})
	if r[0].Text != "[Document not read: text/csv is not supported]" {
		t.Errorf("%q", r[0].Text)
	}
}

func TestRewriteImageEnoughText(t *testing.T) {
	d := &fakeD{text: "a description"}
	x := &fakeX{ocr: map[string]string{"shot": longText}}
	r, _ := NewService(x, d).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{img("shot")})
	if r[0].Text != "[This model can't see images. Text read from the user's image on this Mac:]\n"+longText || len(d.calls) != 0 {
		t.Errorf("%q calls %v", r[0].Text, d.calls)
	}
}

func TestRewriteImageLowTextUsesHelper(t *testing.T) {
	d := &fakeD{text: "A red square."}
	x := &fakeX{ocr: map[string]string{"pic": "OK"}}
	r, n := NewService(x, d).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{img("pic")})
	want := "[This model can't see images. Ollama · kimi-k3 (Ollama Cloud) described the user's image:]\nA red square.\n[Text read from the user's image on this Mac:]\nOK"
	if r[0].Text != want || len(n) != 0 || len(d.calls) != 1 || d.calls[0] != "ollama-kimi-k3" {
		t.Errorf("got %q notices %v calls %v", r[0].Text, n, d.calls)
	}
}

func TestRewriteImageGuardBlockedSaysWhy(t *testing.T) {
	d := &fakeD{}
	x := &fakeX{ocr: map[string]string{"pic": ""}}
	r, _ := NewService(x, d).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), ergo, cat), []Block{img("pic")})
	want := "[This model can't see images. No text was found in the user's image on this Mac, and nothing else in it was seen; image description is blocked by the AWS guard in profile Ollama Cloud first.]"
	if r[0].Text != want || len(d.calls) != 0 {
		t.Errorf("got %q calls %v", r[0].Text, d.calls)
	}
}

// Live probe 2026-12-05: a short label ("HERON 3381", under the 40-character
// threshold) came with "Little or no text was found…" followed by the text;
// Qwen and gpt-oss on Bedrock believed the first sentence and refused. Short
// text is presented as text, with the caveat that the image may show more.
func TestRewriteImageShortTextIsPresentedAsText(t *testing.T) {
	x := &fakeX{ocr: map[string]string{"pic": "HERON 3381"}}
	r, _ := NewService(x, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), ergo, cat), []Block{img("pic")})
	want := "[This model can't see images. Text read from the user's image on this Mac:]\nHERON 3381\n[The image may show more than this text: it was not described (blocked by the AWS guard in profile Ollama Cloud first).]"
	if r[0].Text != want {
		t.Errorf("got  %q\nwant %q", r[0].Text, want)
	}
}

func TestRewriteHelperFailureFallsBackOnce(t *testing.T) {
	d := &fakeD{err: errors.New("429 quota")}
	x := &fakeX{ocr: map[string]string{"a": "AA", "b": "BB"}}
	r, n := NewService(x, d).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{img("a"), img("b")})
	if r[0].Text != "[This model can't see images, and Ollama · kimi-k3 was unavailable. Text read from the user's image on this Mac:]\nAA" ||
		r[1].Text != "[This model can't see images, and Ollama · kimi-k3 was unavailable. Text read from the user's image on this Mac:]\nBB" {
		t.Errorf("%+v", r)
	}
	if len(n) != 1 || n[0].Kind != "image-helper" || n[0].Message != "Ollama · kimi-k3 couldn't describe an image; using text read on this Mac." {
		t.Errorf("notices %+v", n)
	}
	for _, id := range d.calls {
		if id != "ollama-kimi-k3" {
			t.Errorf("called another helper: %v", d.calls)
		}
	}
}

func TestRewriteCachesByHash(t *testing.T) {
	d := &fakeD{text: "desc"}
	x := &fakeX{ocr: map[string]string{"pic": ""}}
	s := NewService(x, d)
	e := profile.Effect(prof("ollama-first"), glm, cat)
	r1, _ := s.Rewrite(context.Background(), e, []Block{img("pic")})
	r2, _ := s.Rewrite(context.Background(), e, []Block{img("pic")})
	if x.ocrCalls != 1 || len(d.calls) != 1 || r1[0].Text != r2[0].Text {
		t.Errorf("ocr %d describe %d", x.ocrCalls, len(d.calls))
	}
	// A different job (profile with helper off) is a different cache entry.
	p := prof("ollama-first")
	p.ImageHelper = config.Helper{}
	s.Rewrite(context.Background(), profile.Effect(p, glm, cat), []Block{img("pic")})
	if x.ocrCalls != 2 {
		t.Errorf("job change should miss the cache: ocr %d", x.ocrCalls)
	}
}

func TestRewriteUnsupportedSource(t *testing.T) {
	b := img("x")
	b.SourceType = "url"
	c := pdf("y")
	c.SourceType = "file"
	r, _ := NewService(&fakeX{}, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{b, c})
	if r[0].Text != "[Image not read: unsupported image source]" || r[1].Text != "[PDF not read: unsupported document source]" {
		t.Errorf("%+v", r)
	}
}

func TestRewriteBadBase64(t *testing.T) {
	b := Block{Kind: "image", MediaType: "image/png", SourceType: "base64", Data: "%%%"}
	r, _ := NewService(&fakeX{}, &fakeD{}).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat), []Block{b})
	if r[0].Text != "[Image not read: the image data couldn't be decoded]" {
		t.Errorf("%q", r[0].Text)
	}
}

func TestRewriteOffEverything(t *testing.T) {
	p := config.Profile{ID: "none", Name: "Nothing", ImageText: config.WhereOff, PDF: config.WhereOff, Search: config.SearchOff, AWSGuard: true}
	x, d := &fakeX{}, &fakeD{}
	r, _ := NewService(x, d).Rewrite(context.Background(), profile.Effect(p, glm, cat), []Block{img("a"), pdf("b")})
	if r[0].Keep || r[1].Keep || r[0].Text != "[Image not read: image reading is off in profile Nothing]" ||
		r[1].Text != "[PDF not read: PDF reading is off in profile Nothing]" || x.ocrCalls+x.pdfCalls+len(d.calls) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestProxyDescriberRequest(t *testing.T) {
	var got map[string]any
	var hdr http.Header
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, hdr = r.URL.Path, r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"A cat."},{"type":"text","text":"Sitting."}]}`)
	}))
	defer srv.Close()
	d := NewProxyDescriber(func() (string, string) { return srv.URL, "sk-master" })
	text, err := d.Describe(context.Background(), kimi, "image/png", "QUJD")
	if err != nil || text != "A cat.\nSitting." {
		t.Fatalf("%q %v", text, err)
	}
	if path != "/v1/messages" || hdr.Get("Authorization") != "Bearer sk-master" || hdr.Get("X-Commander-Tag") != "commander-helper" {
		t.Errorf("path %q headers %v", path, hdr)
	}
	if got["model"] != "ollama-kimi-k3" || got["max_tokens"] != float64(1024) {
		t.Errorf("body %v", got)
	}
	msg := got["messages"].([]any)[0].(map[string]any)["content"].([]any)
	src := msg[0].(map[string]any)["source"].(map[string]any)
	if src["data"] != "QUJD" || src["media_type"] != "image/png" || !strings.Contains(msg[1].(map[string]any)["text"].(string), "Transcribe any text exactly") {
		t.Errorf("content %v", msg)
	}
}

func TestProxyDescriberError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		_, _ = io.WriteString(w, `{"error":"quota"}`)
	}))
	defer srv.Close()
	_, err := NewProxyDescriber(func() (string, string) { return srv.URL, "k" }).Describe(context.Background(), kimi, "image/png", "QUJD")
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("err %v", err)
	}
}

type slowD struct {
	mu    sync.Mutex
	calls int
	delay time.Duration
}

func (s *slowD) Describe(ctx context.Context, h config.Model, mt, data string) (string, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	select {
	case <-time.After(s.delay):
		return "desc", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Review #3: a describe cut short by the hook giving up (context cancelled)
// is not a helper failure and must not stick in the cache.
func TestRewriteCancelledNotCached(t *testing.T) {
	d := &slowD{delay: time.Second}
	x := &fakeX{ocr: map[string]string{"pic": ""}}
	s := NewService(x, d)
	e := profile.Effect(prof("ollama-first"), glm, cat)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Rewrite(ctx, e, []Block{img("pic")})
	d.delay = 0
	r, n := s.Rewrite(context.Background(), e, []Block{img("pic")})
	if !strings.HasPrefix(r[0].Text, "[This model can't see images. Ollama · kimi-k3") || len(n) != 0 || d.calls != 2 {
		t.Errorf("%q notices %v calls %d", r[0].Text, n, d.calls)
	}
}

// Review #3: a real helper failure (quota) is retried after a while.
func TestRewriteFailureExpires(t *testing.T) {
	d := &fakeD{err: errors.New("429")}
	x := &fakeX{ocr: map[string]string{"pic": ""}}
	s := NewService(x, d)
	now := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return now }
	e := profile.Effect(prof("ollama-first"), glm, cat)
	s.Rewrite(context.Background(), e, []Block{img("pic")})
	s.Rewrite(context.Background(), e, []Block{img("pic")})
	if len(d.calls) != 1 {
		t.Fatalf("within the window the failure is cached: %d calls", len(d.calls))
	}
	now = now.Add(11 * time.Minute)
	s.Rewrite(context.Background(), e, []Block{img("pic")})
	if len(d.calls) != 2 {
		t.Errorf("after 10 minutes the helper is tried again: %d calls", len(d.calls))
	}
}

// Review #3: several new images are described in parallel, not one by one.
func TestRewriteDescribesInParallel(t *testing.T) {
	d := &slowD{delay: 300 * time.Millisecond}
	x := &fakeX{ocr: map[string]string{}}
	start := time.Now()
	r, _ := NewService(x, d).Rewrite(context.Background(), profile.Effect(prof("ollama-first"), glm, cat),
		[]Block{img("a"), img("b"), img("c"), img("d")})
	if el := time.Since(start); el > 800*time.Millisecond {
		t.Errorf("4 describes took %v", el)
	}
	for i, x := range r {
		if !strings.HasPrefix(x.Text, "[This model can't see images. Ollama · kimi-k3") {
			t.Errorf("block %d: %q", i, x.Text)
		}
	}
}

// Review #8: a cache hit of a helper failure still raises the notice, so a
// second session hitting the same image is told too (dedup is per session).
func TestRewriteCacheHitKeepsNotice(t *testing.T) {
	d := &fakeD{err: errors.New("quota")}
	x := &fakeX{ocr: map[string]string{"pic": "x"}}
	s := NewService(x, d)
	e := profile.Effect(prof("ollama-first"), glm, cat)
	s.Rewrite(context.Background(), e, []Block{img("pic")})
	_, n := s.Rewrite(context.Background(), e, []Block{img("pic")})
	if len(n) != 1 || n[0].Kind != "image-helper" {
		t.Errorf("notices on cache hit: %+v", n)
	}
}

// A vision model gets the original image, except one with transparent pixels:
// those reach many vision models as black (live probe 2026-12-05: kimi-k2.7-code,
// gemma4 saw black; two invented text). Commander sends it flattened instead.
func TestRewriteFlattensTransparentForVision(t *testing.T) {
	x := &fakeX{}
	s := NewService(x, &fakeD{})
	e := profile.Effect(prof("ollama-first"), kimi, cat)
	r, _ := s.Rewrite(context.Background(), e, []Block{img("clear-logo"), img("opaque-shot")})
	if r[0].Keep || r[0].Image == nil || r[0].Image.MediaType != "image/png" ||
		r[0].Image.Data != base64.StdEncoding.EncodeToString([]byte("FLAT:clear-logo")) || r[0].Text != "" {
		t.Errorf("transparent: %+v", r[0])
	}
	if !r[1].Keep || r[1].Image != nil {
		t.Errorf("opaque: %+v", r[1])
	}
	s.Rewrite(context.Background(), e, []Block{img("clear-logo"), img("opaque-shot")})
	if x.flatCalls != 2 {
		t.Errorf("flatten results are cached: %d calls", x.flatCalls)
	}
	if x.ocrCalls != 0 {
		t.Errorf("a vision model's image is not OCR'd: %d", x.ocrCalls)
	}
}

type jpegX struct{ fakeX }

func (j *jpegX) Flatten(b []byte) ([]byte, bool, error) {
	return []byte("\xff\xd8\xff\xe0jpeg-bytes"), true, nil
}

// The flattened image may come back as JPEG (smaller); its media type follows.
func TestRewriteFlattenedJPEGMediaType(t *testing.T) {
	s := NewService(&jpegX{}, &fakeD{})
	e := profile.Effect(prof("ollama-first"), kimi, cat)
	for i := 0; i < 2; i++ { // second pass: from the cache
		r, _ := s.Rewrite(context.Background(), e, []Block{img("clear")})
		if r[0].Image == nil || r[0].Image.MediaType != "image/jpeg" {
			t.Errorf("pass %d: %+v", i, r[0])
		}
	}
}

// Review #12: every image replacement says the same kind of thing.
func TestRewriteHelperFailureWithoutOCR(t *testing.T) {
	p := prof("ollama-first")
	p.ImageText = config.WhereOff
	r, _ := NewService(&fakeX{}, &fakeD{err: errors.New("down")}).Rewrite(context.Background(), profile.Effect(p, glm, cat), []Block{img("pic")})
	want := "[This model can't see images, and Ollama · kimi-k3 was unavailable, so the user's image wasn't read.]"
	if r[0].Text != want {
		t.Errorf("got  %q\nwant %q", r[0].Text, want)
	}
}

type noticeErr struct{ msg string }

func (e noticeErr) Error() string         { return e.msg }
func (e noticeErr) NoticeMessage() string { return e.msg }

// A helper that is only temporarily unavailable (a local Ollama that isn't
// running) says why in its notice, and the failure isn't remembered: once
// Ollama runs, the next image is described.
func TestRewriteTransientHelperFailureNotCached(t *testing.T) {
	d := &fakeD{err: noticeErr{"Ollama isn't running; start it from Providers to use the local helper."}}
	x := &fakeX{ocr: map[string]string{"a": "AA"}}
	s := NewService(x, d)
	e := profile.Effect(prof("ollama-first"), glm, cat)
	_, n := s.Rewrite(context.Background(), e, []Block{img("a")})
	if len(n) != 1 || n[0].Message != "Ollama isn't running; start it from Providers to use the local helper." {
		t.Fatalf("notices %+v", n)
	}
	d.mu.Lock()
	d.err, d.text = nil, "a red square"
	d.mu.Unlock()
	r, _ := s.Rewrite(context.Background(), e, []Block{img("a")})
	if !strings.Contains(r[0].Text, "a red square") || len(d.calls) != 2 {
		t.Fatalf("second call: %q (calls %v)", r[0].Text, d.calls)
	}
}
