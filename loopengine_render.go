package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	loopOutMaxFPS   = 24
	loopOutMaxWidth = 480
	loopBudgetBytes = 4 << 20
	loopWebPQuality = "80"
)

// LoopSettings is everything the editor lets the user change.
type LoopSettings struct {
	In        int     `json:"in"` // frame index at ClipInfo.FPS; loop plays [In, Out)
	Out       int     `json:"out"`
	Crossfade int     `json:"crossfade"` // 0–12 frames
	PingPong  bool    `json:"pingPong"`
	Zoom      float64 `json:"zoom"` // 1–3
	PosX      float64 `json:"posX"` // 0–1, crop centre
	PosY      float64 `json:"posY"`
	Speed     float64 `json:"speed"` // 0.5–1.5
}

// LoopOutput is a rendered loop.
type LoopOutput struct {
	WebP, Poster []byte
	Frames, W, H int
	FPS, Seconds float64
	OverBudget   bool
}

// normalized clamps settings to the ranges the spec allows.
func (s LoopSettings) normalized() LoopSettings {
	s.Crossfade = clampI(s.Crossfade, 0, 12)
	if s.Zoom == 0 {
		s.Zoom = 1
	}
	s.Zoom = clampF(s.Zoom, 1, 3)
	s.PosX = clampF(s.PosX, 0, 1)
	s.PosY = clampF(s.PosY, 0, 1)
	if s.Speed == 0 {
		s.Speed = 1
	}
	s.Speed = clampF(s.Speed, 0.5, 1.5)
	return s
}

// resampleIndex maps output frame k to a source frame. Frame dropping and the
// per-frame delay must agree, or the loop plays at the wrong speed (the old
// mkmotion cap_frames bug); both derive from outFPS here.
func resampleIndex(k, in int, fps, outFPS, speed float64) int {
	return in + int(math.Floor(float64(k)*speed*fps/outFPS))
}

// applyCrossfade eases the last n frames of loop toward pre (the n frames
// just before the loop's start), so the wrap lands on a frame the motion was
// already heading to. It returns new slices; loop is not modified.
func applyCrossfade(loop, pre [][]byte, n int) [][]byte {
	out := make([][]byte, len(loop))
	copy(out, loop)
	for k := 0; k < n; k++ {
		t := float64(k+1) / float64(n+1)
		i := len(loop) - n + k
		a, b := loop[i], pre[k]
		mix := make([]byte, len(a))
		for j := range a {
			mix[j] = byte(math.Round((1-t)*float64(a[j]) + t*float64(b[j])))
		}
		out[i] = mix
	}
	return out
}

// applyPingPong plays forward then backward, without repeating either end.
func applyPingPong(loop [][]byte) [][]byte {
	out := append([][]byte(nil), loop...)
	for i := len(loop) - 2; i >= 1; i-- {
		out = append(out, loop[i])
	}
	return out
}

// cropRect is the source rectangle of the given aspect (w/h) at zoom,
// centred on (posX, posY) of the source and kept inside it.
func cropRect(srcW, srcH int, aspect, zoom, posX, posY float64) (w, h, x, y int) {
	bw, bh := float64(srcW), float64(srcH)
	if bw/bh > aspect {
		bw = bh * aspect
	} else {
		bh = bw / aspect
	}
	bw, bh = bw/zoom, bh/zoom
	w, h = int(math.Round(bw)), int(math.Round(bh))
	w, h = clampI(w, 2, srcW), clampI(h, 2, srcH)
	x = clampI(int(math.Round(posX*float64(srcW)-float64(w)/2)), 0, srcW-w)
	y = clampI(int(math.Round(posY*float64(srcH)-float64(h)/2)), 0, srcH-h)
	return
}

// loopFrames decodes and assembles the output frames of a loop at width px:
// cropped, resampled for speed, then crossfaded or ping-ponged. It returns the
// frames, their size and the output frame rate.
func loopFrames(ctx context.Context, t LoopTools, src string, info ClipInfo, s LoopSettings, aspect float64, width int) ([][]byte, int, int, float64, error) {
	s = s.normalized()
	if s.In < 0 || s.Out <= s.In || s.Out > info.Frames {
		return nil, 0, 0, 0, fmt.Errorf("the loop's in and out points are outside the clip")
	}
	seconds := float64(s.Out-s.In) / info.FPS / s.Speed
	if seconds > loopMaxSeconds+1e-9 {
		return nil, 0, 0, 0, fmt.Errorf("loop is %.1f s; the limit is 5 s", seconds)
	}
	if aspect <= 0 {
		aspect = float64(info.W) / float64(info.H)
	}
	outFPS := math.Min(loopOutMaxFPS, info.FPS)
	n := int(math.Round(seconds * outFPS))
	if n < 2 {
		return nil, 0, 0, 0, fmt.Errorf("the loop is too short")
	}

	cw, ch, cx, cy := cropRect(info.W, info.H, aspect, s.Zoom, s.PosX, s.PosY)
	ow := minI(width, cw)
	oh := int(math.Round(float64(ow)/aspect/2)) * 2
	ow -= ow % 2

	// Crossfade frames come from just before In, at the same resampling step.
	fade := 0
	if !s.PingPong && s.Crossfade > 0 {
		fade = minI(s.Crossfade, n/3)
		for fade > 0 && resampleIndex(-fade, s.In, info.FPS, outFPS, s.Speed) < 0 {
			fade--
		}
	}
	first := resampleIndex(-fade, s.In, info.FPS, outFPS, s.Speed)
	crop := fmt.Sprintf("crop=%d:%d:%d:%d", cw, ch, cx, cy)
	dec, err := decodeClip(ctx, t, src, info.FPS, float64(first)/info.FPS, float64(s.Out-first)/info.FPS, crop, ow, oh)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if len(dec.Pix) == 0 {
		return nil, 0, 0, 0, fmt.Errorf("no frames could be read from that part of the clip")
	}
	at := func(k int) []byte {
		i := resampleIndex(k, s.In, info.FPS, outFPS, s.Speed) - first
		return dec.Pix[clampI(i, 0, len(dec.Pix)-1)]
	}
	frames := make([][]byte, n)
	for k := range frames {
		frames[k] = at(k)
	}
	if s.PingPong {
		frames = applyPingPong(frames)
	} else if fade > 0 {
		pre := make([][]byte, fade)
		for k := range pre {
			pre[k] = at(k - fade)
		}
		frames = applyCrossfade(frames, pre, fade)
	}
	return frames, ow, oh, outFPS, nil
}

// renderLoop renders the loop as an animated WebP that loops forever, plus a
// PNG poster of its first frame.
func renderLoop(ctx context.Context, t LoopTools, src string, info ClipInfo, s LoopSettings, aspect float64, width int) (LoopOutput, error) {
	frames, w, h, fps, err := loopFrames(ctx, t, src, info, s, aspect, width)
	if err != nil {
		return LoopOutput{}, err
	}
	webp, err := encodeWebP(ctx, t, frames, w, h, fps, 0)
	if err != nil {
		return LoopOutput{}, err
	}
	poster, err := encodePNG(frames[0], w, h)
	if err != nil {
		return LoopOutput{}, err
	}
	return LoopOutput{
		WebP: webp, Poster: poster, Frames: len(frames), W: w, H: h,
		FPS: fps, Seconds: float64(len(frames)) / fps,
		OverBudget: len(webp) > loopBudgetBytes,
	}, nil
}

func rgbImage(pix []byte, w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, j := 0, 0; i+2 < len(pix); i, j = i+3, j+4 {
		img.Pix[j], img.Pix[j+1], img.Pix[j+2], img.Pix[j+3] = pix[i], pix[i+1], pix[i+2], 255
	}
	return img
}

func encodePNG(pix []byte, w, h int) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, rgbImage(pix, w, h)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeWebP writes frames as PNGs to a temp dir and runs img2webp. loops is
// the WebP loop count (0 = forever).
func encodeWebP(ctx context.Context, t LoopTools, frames [][]byte, w, h int, fps float64, loops int) ([]byte, error) {
	if t.Img2webp == "" {
		return nil, fmt.Errorf("img2webp is not installed")
	}
	dir, err := os.MkdirTemp("", "commander-loop-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	delay := strconv.Itoa(int(math.Round(1000 / fps)))
	args := []string{"-loop", strconv.Itoa(loops), "-lossy", "-q", loopWebPQuality}
	for i, f := range frames {
		b, err := encodePNG(f, w, h)
		if err != nil {
			return nil, err
		}
		p := filepath.Join(dir, fmt.Sprintf("f%05d.png", i))
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return nil, err
		}
		args = append(args, "-d", delay, p)
	}
	out := filepath.Join(dir, "out.webp")
	args = append(args, "-o", out)
	if b, err := exec.CommandContext(ctx, t.Img2webp, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("encoding the loop: %v %s", err, strings.TrimSpace(string(b)))
	}
	return os.ReadFile(out)
}

func minI(a, b int) int {
	if a < b {
		return a
	}
	return b
}
