package main

import (
	"math"
	"sort"
)

// Loop finding, ported from the 2026-11-20 spike (findloop.py). A loop plays
// frames [In, Out) and wraps from Out-1 back to In, so the seam step is
// "frame Out-1 to frame In"; it looks right when frame In resembles frame Out
// (the frame that would naturally have come next). Scores are ABSOLUTE
// (0–255 mean abs RGB): dividing by the clip's median frame step rated a
// near-still clip worse than a lively one in the spike.

const (
	loopMinSeconds = 1.5
	loopMaxSeconds = 5.0
	loopSpreadS    = 0.5 // candidates differ by at least this at one end
	loopBlockGrid  = 8   // blocks per side for the worst-block score
	// loopPrefilterPairs is the pair count above which windows are ranked on
	// a ~24 px copy first and only the best are rescored at full size.
	loopPrefilterPairs = 2000
	loopRescoreTop     = 300
)

// SeamScore is how visible the join of a loop is.
type SeamScore struct {
	Global float64 `json:"global"` // mean abs difference, whole frame
	Block  float64 `json:"block"`  // worst 8x8-grid block (a local pop: a hair strand)
	Motion float64 `json:"motion"` // step entering the seam vs the step leaving it
}

// LoopCandidate is one proposed loop window.
type LoopCandidate struct {
	In     int       `json:"in"` // frame index at the clip's decode FPS; loop plays [In, Out)
	Out    int       `json:"out"`
	InS    float64   `json:"inS"`
	OutS   float64   `json:"outS"`
	Score  SeamScore `json:"score"`
	Rating string    `json:"rating"` // "good" | "ok" | "visible"
}

func (s SeamScore) rank() float64 { return s.Global + 0.5*s.Block/3 + 0.5*s.Motion }

// rateSeam turns a raw seam score into the chip the user sees. Thresholds were
// calibrated on the spike clips (locked: 0.6/1.0, found window: 2.57/9.5).
func rateSeam(s SeamScore) string {
	switch {
	case s.Global <= 1.0 && s.Block <= 3:
		return "good"
	case s.Global <= 3.0 && s.Block <= 10:
		return "ok"
	default:
		return "visible"
	}
}

// scoreSeam scores the window [in, out). Callers guarantee 1 <= in < out <= len-1.
func scoreSeam(f Frames, in, out int) SeamScore {
	g, b := frameDiff(f.Pix[out], f.Pix[in], f.W, f.H)
	return SeamScore{Global: g, Block: b, Motion: motionDiff(f.Pix[out], f.Pix[out-1], f.Pix[in], f.Pix[in-1])}
}

// frameDiff returns the mean abs difference over all bytes and the worst
// block mean of the per-pixel channel-mean difference on a grid x grid layout.
func frameDiff(a, b []byte, w, h int) (float64, float64) {
	bw, bh := w/loopBlockGrid, h/loopBlockGrid
	var blocks [loopBlockGrid * loopBlockGrid]float64
	var total float64
	for y := 0; y < h; y++ {
		row := y * w * 3
		by := -1
		if bh > 0 && y < bh*loopBlockGrid {
			by = y / bh
		}
		for x := 0; x < w; x++ {
			i := row + x*3
			d := absDiff(a[i], b[i]) + absDiff(a[i+1], b[i+1]) + absDiff(a[i+2], b[i+2])
			total += d
			if by >= 0 && bw > 0 && x < bw*loopBlockGrid {
				blocks[by*loopBlockGrid+x/bw] += d / 3
			}
		}
	}
	global := total / float64(len(a))
	var worst float64
	if bw > 0 && bh > 0 {
		n := float64(bw * bh)
		for _, v := range blocks {
			worst = math.Max(worst, v/n)
		}
	}
	return global, worst
}

func motionDiff(out, outPrev, in, inPrev []byte) float64 {
	var total float64
	for i := range out {
		v := (int(out[i]) - int(outPrev[i])) - (int(in[i]) - int(inPrev[i]))
		if v < 0 {
			v = -v
		}
		total += float64(v)
	}
	return total / float64(len(out))
}

func absDiff(a, b byte) float64 {
	if a > b {
		return float64(a - b)
	}
	return float64(b - a)
}

type loopPair struct {
	in, out int
	score   SeamScore
}

// findLoops returns up to n candidate windows between 1.5 s and 5 s long,
// best first, whose starts or ends differ by at least 0.5 s.
func findLoops(f Frames, fps float64, n int) []LoopCandidate {
	total := len(f.Pix)
	lo := int(math.Ceil(loopMinSeconds * fps))
	hi := int(math.Floor(loopMaxSeconds * fps))
	var pairs []loopPair
	for in := 1; in < total; in++ {
		for out := in + lo; out <= in+hi && out <= total-1; out++ {
			pairs = append(pairs, loopPair{in: in, out: out})
		}
	}
	if len(pairs) == 0 {
		return []LoopCandidate{}
	}

	// Rank cheaply on a small copy when there are many pairs, then rescore the
	// best at full size. Remaining pairs are rescored lazily if the spread
	// rule has not yet found n distinct windows.
	prefiltered := len(pairs) > loopPrefilterPairs
	if prefiltered {
		small := shrinkFrames(f, 24)
		for i := range pairs {
			pairs[i].score = scoreSeam(small, pairs[i].in, pairs[i].out)
		}
		sortPairs(pairs)
	}
	rescored := 0
	rescore := func(upto int) {
		for ; rescored < upto && rescored < len(pairs); rescored++ {
			p := &pairs[rescored]
			p.score = scoreSeam(f, p.in, p.out)
		}
	}

	spread := int(math.Round(loopSpreadS * fps))
	var picked []loopPair
	pick := func(list []loopPair) {
		picked = picked[:0]
		for _, c := range list {
			distinct := true
			for _, p := range picked {
				if absInt(c.in-p.in) < spread && absInt(c.out-p.out) < spread {
					distinct = false
					break
				}
			}
			if distinct {
				picked = append(picked, c)
				if len(picked) == n {
					return
				}
			}
		}
	}

	if !prefiltered {
		rescore(len(pairs))
		sortPairs(pairs)
		pick(pairs)
	} else {
		for upto := loopRescoreTop; ; upto *= 2 {
			rescore(upto)
			head := append([]loopPair(nil), pairs[:rescored]...)
			sortPairs(head)
			pick(head)
			if len(picked) == n || rescored >= len(pairs) {
				break
			}
		}
	}

	out := make([]LoopCandidate, 0, len(picked))
	for _, p := range picked {
		out = append(out, LoopCandidate{
			In: p.in, Out: p.out,
			InS: float64(p.in) / fps, OutS: float64(p.out) / fps,
			Score: p.score, Rating: rateSeam(p.score),
		})
	}
	return out
}

func sortPairs(p []loopPair) {
	sort.SliceStable(p, func(i, j int) bool {
		ri, rj := p[i].score.rank(), p[j].score.rank()
		if ri != rj {
			return ri < rj
		}
		if p[i].in != p[j].in {
			return p[i].in < p[j].in
		}
		return p[i].out < p[j].out
	})
}

// shrinkFrames box-averages frames down to about width pixels wide.
func shrinkFrames(f Frames, width int) Frames {
	s := f.W / width
	if s <= 1 {
		return f
	}
	w, h := f.W/s, f.H/s
	out := Frames{W: w, H: h, Pix: make([][]byte, len(f.Pix))}
	area := s * s
	for k, src := range f.Pix {
		dst := make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				var r, g, b int
				for dy := 0; dy < s; dy++ {
					row := ((y*s+dy)*f.W + x*s) * 3
					for dx := 0; dx < s; dx++ {
						i := row + dx*3
						r += int(src[i])
						g += int(src[i+1])
						b += int(src[i+2])
					}
				}
				o := (y*w + x) * 3
				dst[o], dst[o+1], dst[o+2] = byte(r/area), byte(g/area), byte(b/area)
			}
		}
		out.Pix[k] = dst
	}
	return out
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
