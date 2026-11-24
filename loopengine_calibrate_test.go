package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCalibrateSeamRatings prints the finder's top candidates for real clips so
// the good/ok/visible thresholds can be checked against what a person sees.
// Skipped unless LOOP_CALIBRATE_CLIPS lists clip paths separated by ':'.
//
//	LOOP_CALIBRATE_CLIPS=a.mp4:b.mov go test -run TestCalibrateSeamRatings -v .
func TestCalibrateSeamRatings(t *testing.T) {
	list := os.Getenv("LOOP_CALIBRATE_CLIPS")
	if list == "" {
		t.Skip("set LOOP_CALIBRATE_CLIPS to run")
	}
	tools, info := findLoopTools()
	if tools.FFmpeg == "" {
		t.Skipf("ffmpeg missing: %+v", info)
	}
	for _, clip := range strings.Split(list, ":") {
		ci, err := probeClip(context.Background(), tools, clip)
		if err != nil {
			t.Errorf("%s: %v", clip, err)
			continue
		}
		w, h := scaledSize(ci, loopAnalysisWidth)
		f, err := decodeClip(context.Background(), tools, clip, ci.FPS, 0, 0, "", w, h)
		if err != nil {
			t.Errorf("%s: %v", clip, err)
			continue
		}
		for i, c := range findLoops(f, ci.FPS, loopCandidateCount) {
			t.Logf("%s #%d %.2f–%.2f s  global %.2f  block %.2f  motion %.2f  → %s",
				filepath.Base(clip), i+1, c.InS, c.OutS, c.Score.Global, c.Score.Block, c.Score.Motion, c.Rating)
		}
	}
}
