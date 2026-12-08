package extract

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/png"
	mrand "math/rand"
	"os"
	"strings"
	"testing"
	"unicode"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func needMac(t *testing.T) {
	t.Helper()
	if !Available() {
		t.Skip("text extraction needs macOS")
	}
}

func nonSpace(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

func TestOCRImageFindsText(t *testing.T) {
	needMac(t)
	got, err := OCRImage(fixture(t, "text.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "PERIWINKLE") || !strings.Contains(got, "4127") {
		t.Errorf("OCR = %q", got)
	}
}

func TestOCRImageNoText(t *testing.T) {
	needMac(t)
	got, err := OCRImage(fixture(t, "photo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if nonSpace(got) >= 40 {
		t.Errorf("OCR of a plain colour found %q", got)
	}
}

func TestOCRImageGarbage(t *testing.T) {
	needMac(t)
	if _, err := OCRImage([]byte("not an image")); err == nil {
		t.Error("want an error for bytes that aren't an image")
	}
}

func TestPDFTextLayer(t *testing.T) {
	needMac(t)
	r, err := PDFText(fixture(t, "text.pdf"), 200_000)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pages != 2 || r.OCRPages != 0 || !strings.Contains(r.Text, "SAFFRON") || r.Truncated {
		t.Errorf("%+v", r)
	}
	if !strings.Contains(r.Text, "--- page 2 ---") {
		t.Errorf("page separator missing: %q", r.Text)
	}
}

func TestPDFScanUsesOCR(t *testing.T) {
	needMac(t)
	r, err := PDFText(fixture(t, "scan.pdf"), 200_000)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pages != 1 || r.OCRPages != 1 || !strings.Contains(r.Text, "PERIWINKLE") {
		t.Errorf("%+v", r)
	}
}

func TestPDFTruncates(t *testing.T) {
	needMac(t)
	r, err := PDFText(fixture(t, "text.pdf"), 20)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || len([]rune(r.Text)) > 20 {
		t.Errorf("%+v", r)
	}
}

func TestPDFGarbage(t *testing.T) {
	needMac(t)
	b := make([]byte, 4096)
	_, _ = rand.Read(b)
	if _, err := PDFText(b, 200_000); err == nil {
		t.Error("want an error for random bytes")
	}
}

// Review #7: a page is rendered at 2x for OCR, but never past 4096 px on its
// long side — a huge media box must not cost gigabytes of memory.
func TestRenderSizeClamped(t *testing.T) {
	cases := []struct{ w, h, ww, wh float64 }{
		{612, 792, 1224, 1584},
		{30000, 30000, 4096, 4096},
		{10000, 100, 4096, 40.96},
	}
	for _, c := range cases {
		w, h := renderSize(c.w, c.h)
		if w != c.ww || h != c.wh {
			t.Errorf("renderSize(%v,%v) = %v,%v want %v,%v", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}

// White text on a transparent background (a dark-mode logo) must not be
// flattened onto white, where it vanishes.
func TestOCRImageWhiteOnClear(t *testing.T) {
	needMac(t)
	got, err := OCRImage(fixture(t, "white-on-clear.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "SAFFRON") {
		t.Errorf("OCR = %q", got)
	}
}

func opaque(t *testing.T, b []byte) bool {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}

func TestFlattenDarkTextOnClear(t *testing.T) {
	needMac(t)
	out, changed, err := Flatten(fixture(t, "text.png"))
	if err != nil || !changed || !opaque(t, out) {
		t.Fatalf("changed %v err %v", changed, err)
	}
	if got, _ := OCRImage(out); !strings.Contains(got, "PERIWINKLE") {
		t.Errorf("flattened image reads %q", got)
	}
}

func TestFlattenWhiteTextOnClear(t *testing.T) {
	needMac(t)
	out, changed, err := Flatten(fixture(t, "white-on-clear.png"))
	if err != nil || !changed || !opaque(t, out) {
		t.Fatalf("changed %v err %v", changed, err)
	}
	if got, _ := OCRImage(out); !strings.Contains(got, "SAFFRON") {
		t.Errorf("flattened image reads %q", got)
	}
}

func TestFlattenOpaqueUnchanged(t *testing.T) {
	needMac(t)
	out, changed, err := Flatten(fixture(t, "photo.png"))
	if err != nil || changed || out != nil {
		t.Errorf("opaque image changed: %v %v", changed, err)
	}
}

func TestFlattenGarbage(t *testing.T) {
	needMac(t)
	if _, _, err := Flatten([]byte("nope")); err == nil {
		t.Error("want an error")
	}
}

// Review #10: a flattened image is sent every turn; past a provider's image
// limit (3.75 MB on Bedrock) every later request would fail. Too large →
// leave the original alone.
func TestFlattenOversizeKeepsOriginal(t *testing.T) {
	needMac(t)
	if testing.Short() {
		t.Skip("builds a large image")
	}
	img := image.NewNRGBA(image.Rect(0, 0, 3000, 3000))
	r := mrand.New(mrand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Intn(256))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, changed, err := Flatten(buf.Bytes())
	if err != nil || changed || out != nil {
		t.Errorf("oversize flatten: changed %v, %d bytes, err %v", changed, len(out), err)
	}
}

// The smaller of PNG and JPEG is sent; both are opaque.
func TestFlattenOutputSmall(t *testing.T) {
	needMac(t)
	in := fixture(t, "text.png")
	out, changed, err := Flatten(in)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if len(out) > MaxFlattenBytes {
		t.Errorf("%d bytes", len(out))
	}
}

// Security review: an image is decoded at most MaxPixels on its long side —
// a small file declaring a huge image (decompression bomb) never becomes a
// full-size bitmap.
func TestDecodeBoundedSize(t *testing.T) {
	needMac(t)
	img := image.NewNRGBA(image.Rect(0, 0, 6000, 40))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	w, h := decodedSize(buf.Bytes())
	if w != MaxPixels || h > 30 || h < 25 {
		t.Errorf("decoded %dx%d, want 4096 wide", w, h)
	}
}

// Security review: scanned pages are OCR'd up to a cap; the rest are named,
// not read.
func TestPDFOCRPageCap(t *testing.T) {
	needMac(t)
	old := maxOCRPages
	maxOCRPages = 0
	defer func() { maxOCRPages = old }()
	r, err := PDFText(fixture(t, "scan.pdf"), 200_000)
	if err != nil {
		t.Fatal(err)
	}
	if r.OCRPages != 0 || !strings.Contains(r.Text, "[page 1 not read: over the limit of 0 scanned pages]") {
		t.Errorf("%+v", r)
	}
}

// Security review: extraction stops at its time budget and says so.
func TestPDFTimeBudget(t *testing.T) {
	needMac(t)
	old := pdfBudget
	pdfBudget = 0
	defer func() { pdfBudget = old }()
	r, err := PDFText(fixture(t, "text.pdf"), 200_000)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || !strings.Contains(r.Text, "[stopped: the PDF took too long to read]") {
		t.Errorf("%+v", r)
	}
}
