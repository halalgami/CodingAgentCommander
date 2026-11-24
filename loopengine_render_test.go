package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/png"
	"strings"
	"testing"
)

func TestResampleIndex(t *testing.T) {
	for _, tc := range []struct {
		speed float64
		want  []int
	}{
		{1, []int{10, 11, 12, 13, 15}},   // 30 fps source, 24 fps out: every 1.25 source frames
		{0.5, []int{10, 10, 11, 11, 12}}, // half speed: every 0.625
	} {
		for k, want := range tc.want {
			if got := resampleIndex(k, 10, 30, 24, tc.speed); got != want {
				t.Errorf("speed %v k %d: got %d, want %d", tc.speed, k, got, want)
			}
		}
	}
}

func TestApplyCrossfade(t *testing.T) {
	loop := [][]byte{{0}, {0}, {0}, {0}, {0}, {0}}
	pre := [][]byte{{100}, {100}}
	out := applyCrossfade(loop, pre, 2)
	got := []byte{out[4][0], out[5][0]}
	if got[0] != 33 || got[1] != 67 {
		t.Errorf("last two frames = %v, want [33 67]", got)
	}
	if out[3][0] != 0 {
		t.Error("frames before the fade must be untouched")
	}
	if loop[5][0] != 0 {
		t.Error("applyCrossfade must not modify its input")
	}
}

func TestApplyPingPong(t *testing.T) {
	in := [][]byte{{'a'}, {'b'}, {'c'}, {'d'}}
	var got string
	for _, f := range applyPingPong(in) {
		got += string(f)
	}
	if got != "abcdcb" {
		t.Errorf("got %q, want abcdcb", got)
	}
}

func TestCropRect(t *testing.T) {
	// A 1920x1080 source cropped to a 9:16 panel at zoom 1, centred.
	w, h, x, y := cropRect(1920, 1080, 9.0/16, 1, 0.5, 0.5)
	if h != 1080 || w != 608 || x != 656 || y != 0 {
		t.Errorf("crop = %dx%d+%d+%d", w, h, x, y)
	}
	// Zoom 2 at the top-left corner stays inside the frame.
	w, h, x, y = cropRect(1920, 1080, 9.0/16, 2, 0, 0)
	if w != 304 || h != 540 || x != 0 || y != 0 {
		t.Errorf("zoomed crop = %dx%d+%d+%d", w, h, x, y)
	}
}

// webpFacts reads frame count, loop count and canvas size from an animated
// WebP's chunks.
func webpFacts(t *testing.T, b []byte) (frames, loops, w, h int) {
	t.Helper()
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		t.Fatalf("not a WebP")
	}
	for i := 12; i+8 <= len(b); {
		id := string(b[i : i+4])
		size := int(binary.LittleEndian.Uint32(b[i+4 : i+8]))
		data := b[i+8 : i+8+size]
		switch id {
		case "VP8X":
			w = int(data[4]) | int(data[5])<<8 | int(data[6])<<16 + 1
			h = int(data[7]) | int(data[8])<<8 | int(data[9])<<16 + 1
		case "ANIM":
			loops = int(binary.LittleEndian.Uint16(data[4:6]))
		case "ANMF":
			frames++
		}
		i += 8 + size + size%2
	}
	return
}

func TestRenderLoopRealClip(t *testing.T) {
	tools := realTools(t)
	if tools.Img2webp == "" {
		t.Skip("img2webp not installed")
	}
	clip := testClip(t, tools, "2", "30")
	info, err := probeClip(context.Background(), tools, clip)
	if err != nil {
		t.Fatal(err)
	}
	s := LoopSettings{In: 0, Out: 60, Crossfade: 5, Zoom: 1, PosX: 0.5, PosY: 0.5, Speed: 1}
	out, err := renderLoop(context.Background(), tools, clip, info, s, 9.0/16, 480)
	if err != nil {
		t.Fatal(err)
	}
	frames, loops, w, h := webpFacts(t, out.WebP)
	if frames != 48 || out.Frames != 48 {
		t.Errorf("frames = %d (reported %d), want 48 (2 s at 24 fps)", frames, out.Frames)
	}
	if loops != 0 {
		t.Errorf("loop count %d, want 0 (forever)", loops)
	}
	if w > 480 || h%2 != 0 || w != out.W || h != out.H {
		t.Errorf("canvas %dx%d, reported %dx%d", w, h, out.W, out.H)
	}
	if out.FPS != 24 || out.Seconds != 2 {
		t.Errorf("fps %v seconds %v", out.FPS, out.Seconds)
	}
	img, err := png.Decode(bytes.NewReader(out.Poster))
	if err != nil || img.Bounds().Dx() != out.W {
		t.Errorf("poster: %v %v", err, img)
	}
}

func TestRenderLoopRefusesOverFiveSeconds(t *testing.T) {
	info := ClipInfo{W: 320, H: 180, SrcFPS: 30, FPS: 30, Frames: 300, Seconds: 10}
	s := LoopSettings{In: 1, Out: 181, Zoom: 1, PosX: 0.5, PosY: 0.5, Speed: 1}
	_, err := renderLoop(context.Background(), LoopTools{}, "unused.mp4", info, s, 1, 240)
	if err == nil || !strings.Contains(err.Error(), "5 s") {
		t.Errorf("err = %v, want the 5 s limit", err)
	}
}
