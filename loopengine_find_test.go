package main

import (
	"math/rand"
	"testing"
)

// periodicFrames builds n frames of w x h whose content repeats every period
// frames, so [i, i+period) is a perfect loop for any i.
func periodicFrames(n, period, w, h int) Frames {
	f := Frames{W: w, H: h, Pix: make([][]byte, n)}
	for k := 0; k < n; k++ {
		p := make([]byte, w*h*3)
		phase := k % period
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				// A bright blob that walks across and back: real motion.
				pos := phase
				if phase > period/2 {
					pos = period - phase
				}
				v := byte(20)
				if dx := x - pos*w/(period/2+1); dx >= -3 && dx <= 3 {
					v = 220
				}
				i := (y*w + x) * 3
				p[i], p[i+1], p[i+2] = v, byte(y*4), byte(x*2)
			}
		}
		f.Pix[k] = p
	}
	return f
}

// panFrames slides a window across random noise one pixel per frame, so no
// frame ever repeats: there is no good loop anywhere.
func panFrames(n, w, h int) Frames {
	rng := rand.New(rand.NewSource(7))
	tw := w + n + 1
	tex := make([]byte, tw*h*3)
	rng.Read(tex)
	f := Frames{W: w, H: h, Pix: make([][]byte, n)}
	for k := 0; k < n; k++ {
		p := make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			copy(p[y*w*3:(y+1)*w*3], tex[(y*tw+k)*3:(y*tw+k+w)*3])
		}
		f.Pix[k] = p
	}
	return f
}

func TestFindLoopsFindsThePeriod(t *testing.T) {
	f := periodicFrames(121, 48, 48, 32) // 5 s at 24 fps, 2 s cycle
	c := findLoops(f, 24, 3)
	if len(c) == 0 {
		t.Fatal("no candidates")
	}
	if span := c[0].Out - c[0].In; span%48 != 0 {
		t.Errorf("top candidate spans %d frames, want a multiple of the 48-frame cycle (%+v)", span, c[0])
	}
	if c[0].Rating != "good" {
		t.Errorf("a perfect loop rates %q, want good (%+v)", c[0].Rating, c[0].Score)
	}
	if c[0].InS != float64(c[0].In)/24 || c[0].OutS != float64(c[0].Out)/24 {
		t.Errorf("seconds not derived from frames: %+v", c[0])
	}
}

func TestFindLoopsNoGoodLoopStillReturnsCandidates(t *testing.T) {
	f := panFrames(121, 48, 32)
	c := findLoops(f, 24, 3)
	if len(c) != 3 {
		t.Fatalf("want 3 candidates even with no good loop, got %d", len(c))
	}
	for _, x := range c {
		if x.Rating != "visible" {
			t.Errorf("a pan has no clean loop; got %q (%+v)", x.Rating, x.Score)
		}
	}
}

func TestFindLoopsWindowsAndSpread(t *testing.T) {
	f := panFrames(121, 32, 16)
	c := findLoops(f, 24, 3)
	for i, x := range c {
		span := float64(x.Out-x.In) / 24
		if span < 1.5 || span > 5 {
			t.Errorf("candidate %d is %.2f s long, outside 1.5–5 s", i, span)
		}
		if x.In < 1 || x.Out > len(f.Pix)-1 {
			t.Errorf("candidate %d [%d,%d) leaves no frame before In or at Out", i, x.In, x.Out)
		}
		for j := 0; j < i; j++ {
			y := c[j]
			if absInt(x.In-y.In) < 12 && absInt(x.Out-y.Out) < 12 {
				t.Errorf("candidates %d and %d are within 0.5 s at both ends", j, i)
			}
		}
	}
}

func TestFindLoopsShortClip(t *testing.T) {
	// 1 s is shorter than the 1.5 s minimum window: nothing to offer.
	if c := findLoops(panFrames(24, 16, 8), 24, 3); len(c) != 0 {
		t.Errorf("want no candidates for a 1 s clip, got %d", len(c))
	}
}

func TestRateSeamBoundaries(t *testing.T) {
	for _, tc := range []struct {
		s    SeamScore
		want string
	}{
		{SeamScore{Global: 1.0, Block: 3}, "good"},
		{SeamScore{Global: 1.01, Block: 3}, "ok"},
		{SeamScore{Global: 1.0, Block: 3.01}, "ok"},
		{SeamScore{Global: 3.0, Block: 10}, "ok"},
		{SeamScore{Global: 3.01, Block: 10}, "visible"},
		{SeamScore{Global: 2, Block: 10.5}, "visible"},
	} {
		if got := rateSeam(tc.s); got != tc.want {
			t.Errorf("rateSeam(%+v) = %q, want %q", tc.s, got, tc.want)
		}
	}
}

func TestScoreSeamIdenticalIsZero(t *testing.T) {
	f := periodicFrames(100, 48, 48, 32)
	s := scoreSeam(f, 10, 58)
	if s.Global != 0 || s.Block != 0 || s.Motion != 0 {
		t.Errorf("a perfect seam scores %+v, want zeros", s)
	}
}

// BenchmarkFindLoops20s is the spec's budget: a 20 s, 30 fps clip at the
// 96 px analysis size must be searched within 5 s.
func BenchmarkFindLoops20s(b *testing.B) {
	f := panFrames(600, 96, 172)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		findLoops(f, 30, 3)
	}
}
