// Package extract reads text out of images and PDFs on this Mac, using the
// operating system's own Vision (OCR) and PDFKit. Nothing leaves the machine.
// On other platforms every call returns ErrUnsupported.
package extract

import (
	"errors"
	"time"
	"unicode"
)

// ErrUnsupported is returned where the OS has no built-in OCR/PDF support.
var ErrUnsupported = errors.New("text extraction needs macOS")

// LowText is the OCR threshold: a page or image with fewer non-whitespace
// characters than this has "little or no text".
const LowText = 40

// Result is the text of a PDF.
type Result struct {
	Text      string
	Pages     int
	OCRPages  int // pages without a text layer, read by OCR
	Truncated bool
}

// NonSpace counts the non-whitespace characters in s.
func NonSpace(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// MaxPixels bounds the long side of any bitmap made for OCR (a rendered PDF
// page, a flattened image): enough for text, and a huge page or image can't
// cost gigabytes of memory.
const MaxPixels = 4096

// renderSize is a page's OCR render size: 2x its media box, scaled down so the
// long side is at most MaxPixels.
func renderSize(w, h float64) (float64, float64) {
	s := 2.0
	if long := max(w, h) * s; long > MaxPixels {
		s = MaxPixels / max(w, h)
	}
	return w * s, h * s
}

// MaxFlattenBytes caps a flattened image: Bedrock's per-image limit (3.75 MB),
// under Anthropic's 5 MB. A larger result is not sent (the original is).
const MaxFlattenBytes = 3_750_000

// Limits on one PDF: scanned pages OCR'd, and wall-clock time. Variables so
// tests can lower them.
var (
	maxOCRPages = 50
	pdfBudget   = 60 * time.Second
)
