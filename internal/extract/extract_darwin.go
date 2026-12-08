//go:build darwin

package extract

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Vision -framework PDFKit -framework AppKit -framework CoreGraphics -framework ImageIO
#include <stdlib.h>
#include <string.h>
#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#import <PDFKit/PDFKit.h>
#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>

static char *cmdr_dup(NSString *s) {
	const char *u = [s UTF8String];
	return strdup(u ? u : "");
}

// cmdr_composite draws the image onto an opaque background, scaled so its
// long side is at most 4096 px (MaxPixels). Transparent pixels would otherwise
// reach Vision — or a vision model — as black, hiding dark text. The
// background contrasts with what is drawn: white, or near-black when the
// visible pixels are mostly light (white text on a clear background would
// vanish on white). *transparent says whether any pixel had alpha < 255.
// Caller releases the result.
static CGImageRef cmdr_composite(CGImageRef img, int *transparent) {
	size_t iw = CGImageGetWidth(img), ih = CGImageGetHeight(img);
	size_t w = iw, h = ih;
	size_t longest = iw > ih ? iw : ih;
	if (longest > 4096) {
		w = (size_t)((double)iw * 4096.0 / (double)longest);
		h = (size_t)((double)ih * 4096.0 / (double)longest);
		if (w < 1) w = 1;
		if (h < 1) h = 1;
	}
	*transparent = 0;
	double lum = 0, weight = 0;
	CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
	CGImageAlphaInfo ai = CGImageGetAlphaInfo(img);
	int mayAlpha = !(ai == kCGImageAlphaNone || ai == kCGImageAlphaNoneSkipLast || ai == kCGImageAlphaNoneSkipFirst);
	if (mayAlpha) {
		CGContextRef probe = CGBitmapContextCreate(NULL, w, h, 8, w * 4, cs, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
		if (probe) {
			CGContextClearRect(probe, CGRectMake(0, 0, w, h));
			CGContextDrawImage(probe, CGRectMake(0, 0, w, h), img);
			const unsigned char *px = CGBitmapContextGetData(probe);
			for (size_t k = 0; k < w * h; k++) {
				unsigned a = px[k * 4 + 3];
				if (a < 255) *transparent = 1;
				if (a > 0) {
					double r = px[k * 4] / (double)a, g = px[k * 4 + 1] / (double)a, b = px[k * 4 + 2] / (double)a;
					lum += (0.2126 * r + 0.7152 * g + 0.0722 * b) * a;
					weight += a;
				}
			}
			CGContextRelease(probe);
		}
	}
	double bg = (weight > 0 && lum / weight > 0.6) ? 0.12 : 1.0;
	CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, 0, cs, (CGBitmapInfo)kCGImageAlphaNoneSkipLast);
	CGColorSpaceRelease(cs);
	if (!ctx) {
		return NULL; // couldn't flatten: callers fall back to the original
	}
	CGContextSetRGBFillColor(ctx, bg, bg, bg, 1);
	CGContextFillRect(ctx, CGRectMake(0, 0, w, h));
	CGContextDrawImage(ctx, CGRectMake(0, 0, w, h), img);
	CGImageRef out = CGBitmapContextCreateImage(ctx);
	CGContextRelease(ctx);
	return out; // NULL when it failed
}

// cmdr_encode writes img as type (public.png / public.jpeg); NULL on failure.
static CFMutableDataRef cmdr_encode(CGImageRef img, CFStringRef type, int jpeg) {
	CFMutableDataRef buf = CFDataCreateMutable(NULL, 0);
	CGImageDestinationRef dst = CGImageDestinationCreateWithData(buf, type, 1, NULL);
	if (!dst) {
		CFRelease(buf);
		return NULL;
	}
	NSDictionary *opts = jpeg ? @{(__bridge id)kCGImageDestinationLossyCompressionQuality: @0.9} : nil;
	CGImageDestinationAddImage(dst, img, (__bridge CFDictionaryRef)opts);
	int ok = CGImageDestinationFinalize(dst);
	CFRelease(dst);
	if (!ok) {
		CFRelease(buf);
		return NULL;
	}
	return buf;
}

// cmdr_decode decodes at most 4096 px on the long side (MaxPixels), so a
// small file declaring a huge image (a decompression bomb) never becomes a
// full-size bitmap. Images declaring more than 100 megapixels are refused
// before decoding. NULL when it isn't an image or is refused.
static CGImageRef cmdr_decode(const void *data, size_t n) {
	NSData *d = [NSData dataWithBytes:data length:n];
	CGImageSourceRef src = CGImageSourceCreateWithData((__bridge CFDataRef)d, NULL);
	if (!src) {
		return NULL;
	}
	CFDictionaryRef props = CGImageSourceCopyPropertiesAtIndex(src, 0, NULL);
	double pw = 0, ph = 0;
	if (props) {
		CFNumberRef w = CFDictionaryGetValue(props, kCGImagePropertyPixelWidth);
		CFNumberRef h = CFDictionaryGetValue(props, kCGImagePropertyPixelHeight);
		if (w) CFNumberGetValue(w, kCFNumberDoubleType, &pw);
		if (h) CFNumberGetValue(h, kCFNumberDoubleType, &ph);
		CFRelease(props);
	}
	if (pw <= 0 || ph <= 0 || pw * ph > 100e6) {
		CFRelease(src);
		return NULL;
	}
	NSDictionary *opts = @{
		(__bridge id)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
		(__bridge id)kCGImageSourceThumbnailMaxPixelSize: @4096,
		(__bridge id)kCGImageSourceCreateThumbnailWithTransform: @YES,
	};
	CGImageRef img = CGImageSourceCreateThumbnailAtIndex(src, 0, (__bridge CFDictionaryRef)opts);
	CFRelease(src);
	return img;
}

static void cmdr_decoded_size(const void *data, size_t n, size_t *w, size_t *h) {
	@autoreleasepool {
		CGImageRef img = cmdr_decode(data, n);
		*w = img ? CGImageGetWidth(img) : 0;
		*h = img ? CGImageGetHeight(img) : 0;
		if (img) CGImageRelease(img);
	}
}

// cmdr_flatten_png: 0 = flattened (*out/*outn malloc'd: the smaller of PNG
// and JPEG, at most max bytes), 1 = leave the original (already opaque, or
// the result would be too large or couldn't be made), 2 = not an image.
static int cmdr_flatten_png(const void *data, size_t n, size_t max, void **out, size_t *outn) {
	@autoreleasepool {
		CGImageRef img = cmdr_decode(data, n);
		if (!img) {
			return 2;
		}
		int transparent = 0;
		CGImageRef flat = cmdr_composite(img, &transparent);
		CGImageRelease(img);
		if (!flat) {
			return 1;
		}
		if (!transparent) {
			CGImageRelease(flat);
			return 1;
		}
		CFMutableDataRef png = cmdr_encode(flat, CFSTR("public.png"), 0);
		CFMutableDataRef jpg = cmdr_encode(flat, CFSTR("public.jpeg"), 1);
		CGImageRelease(flat);
		CFMutableDataRef best = png;
		if (!best || (jpg && CFDataGetLength(jpg) < CFDataGetLength(best))) {
			best = jpg;
		}
		int rc = 1;
		if (best && (size_t)CFDataGetLength(best) <= max) {
			size_t len = (size_t)CFDataGetLength(best);
			void *mem = malloc(len);
			if (mem) {
				memcpy(mem, CFDataGetBytePtr(best), len);
				*out = mem;
				*outn = len;
				rc = 0;
			}
		}
		if (png) CFRelease(png);
		if (jpg) CFRelease(jpg);
		return rc;
	}
}

// cmdr_ocr_cg runs accurate text recognition on one image; nil on failure.
static NSString *cmdr_ocr_cg(CGImageRef src, NSError **err) {
	int transparent = 0;
	CGImageRef img = cmdr_composite(src, &transparent);
	if (!img) {
		img = CGImageRetain(src); // couldn't flatten: read the original
	}
	VNRecognizeTextRequest *req = [[VNRecognizeTextRequest alloc] init];
	req.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
	req.usesLanguageCorrection = YES;
	VNImageRequestHandler *h = [[VNImageRequestHandler alloc] initWithCGImage:img options:@{}];
	BOOL ok = [h performRequests:@[req] error:err];
	CGImageRelease(img);
	if (!ok) {
		return nil;
	}
	NSMutableArray<NSString *> *lines = [NSMutableArray array];
	for (VNRecognizedTextObservation *o in req.results) {
		VNRecognizedText *t = [[o topCandidates:1] firstObject];
		if (t) {
			[lines addObject:t.string];
		}
	}
	return [lines componentsJoinedByString:@"\n"];
}

// Each function returns 0 on success; *out is malloc'd text or an error message.
static int cmdr_ocr_image(const void *data, size_t n, char **out) {
	@autoreleasepool {
		CGImageRef img = cmdr_decode(data, n);
		if (!img) {
			*out = cmdr_dup(@"not an image");
			return 1;
		}
		NSError *err = nil;
		NSString *s = cmdr_ocr_cg(img, &err);
		CGImageRelease(img);
		if (!s) {
			*out = cmdr_dup(err ? err.localizedDescription : @"OCR failed");
			return 1;
		}
		*out = cmdr_dup(s);
		return 0;
	}
}

static void *cmdr_pdf_open(const void *data, size_t n, int *pages) {
	@autoreleasepool {
		PDFDocument *doc = [[PDFDocument alloc] initWithData:[NSData dataWithBytes:data length:n]];
		if (!doc || doc.pageCount == 0) {
			return NULL;
		}
		*pages = (int)doc.pageCount;
		return (void *)CFBridgingRetain(doc);
	}
}

static void cmdr_pdf_close(void *h) {
	@autoreleasepool {
		if (h) {
			CFBridgingRelease(h);
		}
	}
}

static int cmdr_pdf_page_text(void *h, int i, char **out) {
	@autoreleasepool {
		PDFPage *p = [(__bridge PDFDocument *)h pageAtIndex:(NSUInteger)i];
		*out = cmdr_dup(p.string ?: @"");
		return 0;
	}
}

static void cmdr_pdf_page_size(void *h, int i, double *w, double *hh) {
	@autoreleasepool {
		PDFPage *p = [(__bridge PDFDocument *)h pageAtIndex:(NSUInteger)i];
		NSRect b = [p boundsForBox:kPDFDisplayBoxMediaBox];
		*w = b.size.width;
		*hh = b.size.height;
	}
}

// cmdr_pdf_page_ocr renders the page at w x h (renderSize) and reads it.
static int cmdr_pdf_page_ocr(void *h, int i, double w, double hh, char **out) {
	@autoreleasepool {
		PDFPage *p = [(__bridge PDFDocument *)h pageAtIndex:(NSUInteger)i];
		NSImage *im = [p thumbnailOfSize:NSMakeSize(w, hh) forBox:kPDFDisplayBoxMediaBox];
		CGImageRef cg = [im CGImageForProposedRect:NULL context:nil hints:nil];
		if (!cg) {
			*out = cmdr_dup(@"page could not be rendered");
			return 1;
		}
		NSError *err = nil;
		NSString *s = cmdr_ocr_cg(cg, &err);
		if (!s) {
			*out = cmdr_dup(err ? err.localizedDescription : @"OCR failed");
			return 1;
		}
		*out = cmdr_dup(s);
		return 0;
	}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"
)

// Available reports whether this platform can extract text.
func Available() bool { return true }

func take(p *C.char) string {
	s := C.GoString(p)
	C.free(unsafe.Pointer(p))
	return s
}

func cbytes(data []byte) (unsafe.Pointer, C.size_t) {
	if len(data) == 0 {
		return nil, 0
	}
	return unsafe.Pointer(&data[0]), C.size_t(len(data))
}

// OCRImage returns the text Vision recognises in an image (lines joined by \n).
func OCRImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty image")
	}
	ptr, n := cbytes(data)
	var out *C.char
	rc := C.cmdr_ocr_image(ptr, n, &out)
	s := take(out)
	if rc != 0 {
		return "", errors.New(s)
	}
	return s, nil
}

// PDFText returns a PDF's text, page by page. Pages with less than LowText
// non-whitespace characters are rendered and read by OCR. It stops at maxChars
// characters and sets Truncated.
func PDFText(data []byte, maxChars int) (Result, error) {
	if len(data) == 0 {
		return Result{}, errors.New("empty PDF")
	}
	ptr, n := cbytes(data)
	var pages C.int
	h := C.cmdr_pdf_open(ptr, n, &pages)
	if h == nil {
		return Result{}, errors.New("not a readable PDF")
	}
	defer C.cmdr_pdf_close(h)

	r := Result{Pages: int(pages)}
	var b strings.Builder
	start := time.Now()
	for i := 0; i < r.Pages; i++ {
		if time.Since(start) >= pdfBudget {
			b.WriteString("\n\n[stopped: the PDF took too long to read]")
			r.Truncated = true
			break
		}
		var out *C.char
		C.cmdr_pdf_page_text(h, C.int(i), &out)
		text := take(out)
		if NonSpace(text) < LowText && r.OCRPages >= maxOCRPages {
			text = fmt.Sprintf("[page %d not read: over the limit of %d scanned pages]", i+1, maxOCRPages)
		} else if NonSpace(text) < LowText {
			var pw, ph C.double
			C.cmdr_pdf_page_size(h, C.int(i), &pw, &ph)
			rw, rh := renderSize(float64(pw), float64(ph))
			var o *C.char
			if C.cmdr_pdf_page_ocr(h, C.int(i), C.double(rw), C.double(rh), &o) == 0 {
				text = take(o)
				r.OCRPages++
			} else {
				_ = take(o)
			}
		}
		if i > 0 {
			fmt.Fprintf(&b, "\n\n--- page %d ---\n", i+1)
		}
		b.WriteString(strings.TrimSpace(text))
		if maxChars > 0 && b.Len() > maxChars*4 {
			break // enough text (bytes ≥ runes): stop reading and OCRing pages
		}
	}
	all := []rune(b.String())
	if maxChars > 0 && len(all) > maxChars {
		all, r.Truncated = all[:maxChars], true
	}
	r.Text = string(all)
	return r, nil
}

// Flatten puts an image with transparent pixels onto a contrasting opaque
// background and returns it as PNG or JPEG, whichever is smaller. changed is
// false (and out nil) when the image is already opaque, or when the result
// would exceed MaxFlattenBytes or can't be made — the original is used then.
func Flatten(data []byte) (out []byte, changed bool, err error) {
	if len(data) == 0 {
		return nil, false, errors.New("empty image")
	}
	ptr, n := cbytes(data)
	var buf unsafe.Pointer
	var size C.size_t
	switch C.cmdr_flatten_png(ptr, n, C.size_t(MaxFlattenBytes), &buf, &size) {
	case 0:
		out = C.GoBytes(buf, C.int(size))
		C.free(buf)
		return out, true, nil
	case 1:
		return nil, false, nil
	}
	return nil, false, errors.New("not an image")
}

// decodedSize is the size an image decodes to (tests).
func decodedSize(data []byte) (int, int) {
	ptr, n := cbytes(data)
	var w, h C.size_t
	C.cmdr_decoded_size(ptr, n, &w, &h)
	return int(w), int(h)
}
