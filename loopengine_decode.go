package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	loopClipMaxSeconds = 60
	loopClipMaxBytes   = 500 << 20
	// loopMaxAnalysisFPS caps the rate every decode is normalised to, so
	// frame index i always means time i/FPS whatever the source rate.
	loopMaxAnalysisFPS = 30
)

// loopClipExts are the clip types the editor accepts.
var loopClipExts = map[string]bool{
	".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".gif": true, ".webp": true,
}

// ClipInfo describes a source clip. FPS is the normalised decode rate.
type ClipInfo struct {
	W       int     `json:"w"`
	H       int     `json:"h"`
	SrcFPS  float64 `json:"srcFps"`
	FPS     float64 `json:"fps"`
	Frames  int     `json:"frames"`
	Seconds float64 `json:"seconds"`
}

// Frames is a run of decoded rgb24 frames, one slice per frame.
type Frames struct {
	W, H int
	Pix  [][]byte
}

func probeClip(ctx context.Context, t LoopTools, path string) (ClipInfo, error) {
	if !loopClipExts[strings.ToLower(filepath.Ext(path))] {
		return ClipInfo{}, fmt.Errorf("%s is not a clip type the editor reads (mp4, mov, m4v, webm, gif, webp)", filepath.Base(path))
	}
	fi, err := os.Stat(path)
	if err != nil {
		return ClipInfo{}, err
	}
	if fi.Size() > loopClipMaxBytes {
		return ClipInfo{}, fmt.Errorf("the clip is %d MB; the limit is 500 MB", fi.Size()>>20)
	}
	out, err := exec.CommandContext(ctx, t.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate,avg_frame_rate:format=duration",
		"-of", "json", path).Output()
	if err != nil {
		return ClipInfo{}, fmt.Errorf("reading the clip: %w", err)
	}
	var doc struct {
		Streams []struct {
			Width, Height int
			RFrameRate    string `json:"r_frame_rate"`
			AvgFrameRate  string `json:"avg_frame_rate"`
		}
		Format struct {
			Duration string
		}
	}
	if err := json.Unmarshal(out, &doc); err != nil || len(doc.Streams) == 0 {
		return ClipInfo{}, fmt.Errorf("the clip has no video stream")
	}
	s := doc.Streams[0]
	fps := parseRate(s.AvgFrameRate)
	if fps <= 0 {
		fps = parseRate(s.RFrameRate)
	}
	dur, _ := strconv.ParseFloat(doc.Format.Duration, 64)
	if s.Width <= 0 || s.Height <= 0 || fps <= 0 || dur <= 0 {
		return ClipInfo{}, fmt.Errorf("the clip's size, frame rate or length could not be read")
	}
	if dur > loopClipMaxSeconds {
		return ClipInfo{}, fmt.Errorf("the clip is %.0f s long; the limit is 60 s", dur)
	}
	use := math.Min(fps, loopMaxAnalysisFPS)
	return ClipInfo{
		W: s.Width, H: s.Height, SrcFPS: fps, FPS: use,
		Frames: int(math.Floor(dur * use)), Seconds: dur,
	}, nil
}

func parseRate(r string) float64 {
	n, d, ok := strings.Cut(r, "/")
	if !ok {
		f, _ := strconv.ParseFloat(r, 64)
		return f
	}
	nf, _ := strconv.ParseFloat(n, 64)
	df, _ := strconv.ParseFloat(d, 64)
	if df == 0 {
		return 0
	}
	return nf / df
}

// scaledSize is the clip scaled to width, with an even height (encoders and
// ffmpeg's scale=-2 both want one).
func scaledSize(info ClipInfo, width int) (int, int) {
	h := int(math.Round(float64(info.H)*float64(width)/float64(info.W)/2)) * 2
	if h < 2 {
		h = 2
	}
	return width, h
}

// decodeClip decodes [startS, startS+durS) of path (the whole clip when durS
// <= 0) at fps, optionally cropped (an ffmpeg crop=w:h:x:y expression), then
// scaled to w x h, as rgb24.
func decodeClip(ctx context.Context, t LoopTools, path string, fps, startS, durS float64, crop string, w, h int) (Frames, error) {
	filters := []string{"fps=" + strconv.FormatFloat(fps, 'f', -1, 64)}
	if crop != "" {
		filters = append(filters, crop)
	}
	filters = append(filters, fmt.Sprintf("scale=%d:%d:flags=area", w, h))
	args := []string{"-v", "error"}
	if startS > 0 {
		args = append(args, "-ss", strconv.FormatFloat(startS, 'f', 4, 64))
	}
	args = append(args, "-i", path)
	if durS > 0 {
		args = append(args, "-t", strconv.FormatFloat(durS, 'f', 4, 64))
	}
	args = append(args, "-vf", strings.Join(filters, ","), "-f", "rawvideo", "-pix_fmt", "rgb24", "-an", "-")
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return Frames{}, fmt.Errorf("decoding the clip: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	size := w * h * 3
	n := len(raw) / size
	f := Frames{W: w, H: h, Pix: make([][]byte, n)}
	for i := 0; i < n; i++ {
		f.Pix[i] = raw[i*size : (i+1)*size : (i+1)*size]
	}
	return f, nil
}
