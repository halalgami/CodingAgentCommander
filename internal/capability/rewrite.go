// Package capability supplies what routed models lack: it turns image and PDF
// blocks a model can't read into text (on this Mac, or via a helper model the
// profile names) and answers Claude Code's web searches. Every replacement
// says where its text came from, so a model never takes missing content as
// real (spec §6.2).
package capability

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/extract"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
)

// MaxPDFChars caps extracted PDF text.
const MaxPDFChars = 200_000

// Concurrency and time limits. Describes run in parallel and stop inside the
// hook's own 120 s wait, so one slow helper can't make the hook give up on
// every block of a turn (review #3).
const (
	parallel       = 4
	describeBudget = 100 * time.Second
	failureTTL     = 10 * time.Minute
)

// Block is an image or document block from a request, as the hook sends it.
type Block struct {
	Kind       string `json:"kind"` // "image" | "document"
	MediaType  string `json:"mediaType"`
	Data       string `json:"data"` // base64
	SourceType string `json:"sourceType"`
}

// Replacement is what to put in a block's place. Keep leaves the block as it
// is (the model reads it natively); Image swaps in a different image (a
// transparent one flattened for a vision model); otherwise Text replaces it.
type Replacement struct {
	Keep  bool        `json:"keep"`
	Text  string      `json:"text,omitempty"`
	Image *ImageBlock `json:"image,omitempty"`
}

// ImageBlock is a replacement image, base64-encoded.
type ImageBlock struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

// Notice is something the user should hear about once per session.
type Notice struct {
	Kind    string
	Message string
}

// Extractor reads text on this Mac (internal/extract in production).
type Extractor interface {
	OCRImage(data []byte) (string, error)
	PDFText(data []byte, maxChars int) (extract.Result, error)
	Flatten(data []byte) (out []byte, changed bool, err error)
}

// Describer asks a helper model to describe an image.
type Describer interface {
	Describe(ctx context.Context, helper config.Model, mediaType, data string) (string, error)
}

// Service rewrites blocks. Safe for concurrent use.
type Service struct {
	Extract Extractor
	Helper  Describer
	cache   *lru
	now     func() time.Time // tests replace it
}

// NewService returns a Service with an empty cache.
func NewService(x Extractor, d Describer) *Service {
	return &Service{Extract: x, Helper: d, cache: newLRU(), now: time.Now}
}

// MacExtractor is the production Extractor.
type MacExtractor struct{}

func (MacExtractor) OCRImage(b []byte) (string, error) { return extract.OCRImage(b) }
func (MacExtractor) PDFText(b []byte, n int) (extract.Result, error) {
	return extract.PDFText(b, n)
}
func (MacExtractor) Flatten(b []byte) ([]byte, bool, error) { return extract.Flatten(b) }

// Rewrite returns one Replacement per block, in order, and the notices raised.
func (s *Service) Rewrite(ctx context.Context, e profile.Effective, blocks []Block) ([]Replacement, []Notice) {
	out := make([]Replacement, len(blocks))
	raised := make([]*Notice, len(blocks))
	ctx, cancel := context.WithTimeout(ctx, describeBudget)
	defer cancel()
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, b := range blocks {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, b Block) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i], raised[i] = s.one(ctx, e, b)
		}(i, b)
	}
	wg.Wait()
	var notices []Notice
	seen := map[string]bool{}
	for _, n := range raised {
		if n != nil && !seen[n.Kind] {
			seen[n.Kind] = true
			notices = append(notices, *n)
		}
	}
	return out, notices
}

func (s *Service) one(ctx context.Context, e profile.Effective, b Block) (Replacement, *Notice) {
	name := e.Profile.Name
	switch b.Kind {
	case "document":
		if config.SupportsPDF(e.Model) {
			return Replacement{Keep: true}, nil
		}
		if b.SourceType != "base64" {
			return text("[PDF not read: unsupported document source]"), nil
		}
		if b.MediaType != "application/pdf" {
			return text("[Document not read: " + b.MediaType + " is not supported]"), nil
		}
		if e.PDF != config.WhereMac {
			return text("[PDF not read: PDF reading is off in profile " + name + "]"), nil
		}
	default:
		if config.SupportsVision(e.Model) {
			return s.forVision(b), nil
		}
		if b.SourceType != "base64" {
			return text("[Image not read: unsupported image source]"), nil
		}
		if e.ImageText != config.WhereMac && e.Helper == nil {
			return text("[Image not read: image reading is off in profile " + name + "]"), nil
		}
	}
	raw, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil {
		if b.Kind == "document" {
			return text("[PDF not read: the document data couldn't be decoded]"), nil
		}
		return text("[Image not read: the image data couldn't be decoded]"), nil
	}
	key := s.key(raw, b.Kind, e)
	if c, ok := s.cache.get(key, s.now()); ok {
		// The notice comes back too: dedup is per session (capNotice), and
		// another session hitting this entry must still be told.
		return text(c.text), c.notice
	}
	var c cached
	if b.Kind == "document" {
		c = s.pdf(raw)
	} else {
		c = s.image(ctx, e, b, raw)
	}
	switch {
	case ctx.Err() != nil, c.noCache:
		// Cut short (the hook gave up, or the budget ran out), or a condition
		// the user can fix now: not a verdict on the helper, so nothing is
		// remembered.
	case c.notice != nil:
		c.expires = s.now().Add(failureTTL) // a quota error recovers
		s.cache.put(key, c)
	default:
		s.cache.put(key, c)
	}
	return text(c.text), c.notice
}

func text(t string) Replacement { return Replacement{Text: t} }

// key identifies the block's content and the job done to it, so a profile
// change re-reads instead of reusing another job's result.
func (s *Service) key(raw []byte, kind string, e profile.Effective) string {
	sum := sha256.Sum256(raw)
	helper := "none"
	if e.Helper != nil {
		helper = e.Helper.ID
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%t|%s", hex.EncodeToString(sum[:]), kind,
		e.ImageText, e.PDF, helper, e.OnlyLowText, e.HelperBlocked)
}

func (s *Service) pdf(raw []byte) cached {
	r, err := s.Extract.PDFText(raw, MaxPDFChars)
	if err != nil {
		return cached{text: "[PDF not read: the text couldn't be extracted on this Mac]"}
	}
	head := fmt.Sprintf("[PDF text extracted on this Mac — %d page", r.Pages)
	if r.Pages != 1 {
		head += "s"
	}
	if r.OCRPages > 0 {
		head += fmt.Sprintf(", %d by OCR", r.OCRPages)
	}
	if r.Truncated {
		head += ", truncated at 200,000 characters"
	}
	return cached{text: head + "]\n" + r.Text}
}

func (s *Service) image(ctx context.Context, e profile.Effective, b Block, raw []byte) cached {
	var ocr string
	if e.ImageText == config.WhereMac {
		ocr, _ = s.Extract.OCRImage(raw) // an OCR error reads as "no text"
		ocr = strings.TrimSpace(ocr)
	}
	enough := extract.NonSpace(ocr) >= extract.LowText
	if e.ImageText == config.WhereMac && enough && (e.OnlyLowText || e.Helper == nil) {
		return cached{text: "[This model can't see images. Text read from the user's image on this Mac:]\n" + ocr}
	}
	if e.Helper != nil {
		label := e.Helper.Label
		desc, err := s.Helper.Describe(ctx, *e.Helper, b.MediaType, b.Data)
		if err == nil {
			t := "[This model can't see images. " + label + " (" + profile.HelperWhere(e.Helper.Provider) + ") described the user's image:]\n" + strings.TrimSpace(desc)
			if ocr != "" {
				t += "\n[Text read from the user's image on this Mac:]\n" + ocr
			}
			return cached{text: t}
		}
		n := &Notice{Kind: "image-helper", Message: label + " couldn't describe an image; using text read on this Mac."}
		// A helper that knows why it's unavailable, and that it's temporary,
		// says so (and the failure isn't cached).
		var why interface{ NoticeMessage() string }
		temporary := errors.As(err, &why)
		if e.ImageText != config.WhereMac {
			n.Message = label + " couldn't describe an image."
			if temporary {
				n.Message = why.NoticeMessage()
			}
			return cached{text: "[This model can't see images, and " + label + " was unavailable, so the user's image wasn't read.]", notice: n, noCache: temporary}
		}
		if temporary {
			n.Message = why.NoticeMessage()
		}
		return cached{text: "[This model can't see images, and " + label + " was unavailable. Text read from the user's image on this Mac:]\n" + ocr, notice: n, noCache: temporary}
	}
	if ocr == "" {
		return cached{text: "[This model can't see images. No text was found in the user's image on this Mac, and nothing else in it was seen; image description is " +
			e.HelperBlocked + " in profile " + e.Profile.Name + ".]"}
	}
	// Short text (a label, a button) is still the text: lead with it, the
	// caveat after. Opening with "little or no text" or with the caveat made
	// weaker models refuse (live A/B, 2026-12-05: this form read 13/15, and
	// the misses only said they couldn't see the image).
	return cached{text: "[This model can't see images. Text read from the user's image on this Mac:]\n" + ocr +
		"\n[The image may show more than this text: it was not described (" + e.HelperBlocked + " in profile " + e.Profile.Name + ").]"}
}

// forVision passes an image to a model that reads images itself — unless it
// has transparent pixels, which many vision models see as black (and then
// describe something invented). Those go on a contrasting opaque background.
func (s *Service) forVision(b Block) Replacement {
	if b.SourceType != "base64" {
		return Replacement{Keep: true}
	}
	raw, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil {
		return Replacement{Keep: true}
	}
	sum := sha256.Sum256(raw)
	key := hex.EncodeToString(sum[:]) + "|flatten"
	if c, ok := s.cache.get(key, s.now()); ok {
		if c.text == "" {
			return Replacement{Keep: true}
		}
		return Replacement{Image: &ImageBlock{MediaType: c.media, Data: c.text}}
	}
	out, changed, err := s.Extract.Flatten(raw)
	if err != nil || !changed {
		s.cache.put(key, cached{})
		return Replacement{Keep: true}
	}
	media := "image/png"
	if len(out) >= 2 && out[0] == 0xff && out[1] == 0xd8 {
		media = "image/jpeg" // Flatten sends the smaller of PNG and JPEG
	}
	enc := base64.StdEncoding.EncodeToString(out)
	s.cache.put(key, cached{text: enc, media: media})
	return Replacement{Image: &ImageBlock{MediaType: media, Data: enc}}
}
