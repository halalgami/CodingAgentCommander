//go:build !darwin

package extract

// Available reports whether this platform can extract text.
func Available() bool { return false }

// OCRImage is unsupported off macOS.
func OCRImage(data []byte) (string, error) { return "", ErrUnsupported }

// PDFText is unsupported off macOS.
func PDFText(data []byte, maxChars int) (Result, error) { return Result{}, ErrUnsupported }

// Flatten is unsupported off macOS.
func Flatten(data []byte) ([]byte, bool, error) { return nil, false, ErrUnsupported }

// decodedSize exists for the macOS decode-bound test, which skips elsewhere.
func decodedSize(data []byte) (int, int) { return 0, 0 }
