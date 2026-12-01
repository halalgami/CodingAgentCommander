package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeTool writes an executable shell script named name into dir that prints
// out on stdout. On Windows it is named name.exe so exec.LookPath finds it;
// it cannot run there, so tests that execute it call needsShell first.
func fakeTool(t *testing.T, dir, name, out string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	script := "#!/bin/sh\ncat <<'JSON'\n" + out + "\nJSON\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestFindLoopToolsReportsMissingWebp(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "ffmpeg", "")
	fakeTool(t, dir, "ffprobe", "")
	t.Setenv("PATH", dir)

	tools, info := findLoopTools()
	if info.OK {
		t.Fatal("img2webp is missing, so making loops is not OK")
	}
	if strings.Join(info.Missing, ",") != "webp" {
		t.Errorf("missing = %v, want [webp]", info.Missing)
	}
	if !strings.Contains(info.Hint, "webp") {
		t.Errorf("hint %q must name the package", info.Hint)
	}
	if tools.FFmpeg == "" || tools.FFprobe == "" || tools.Img2webp != "" {
		t.Errorf("tools = %+v", tools)
	}
}

func TestFindLoopToolsAllPresent(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"ffmpeg", "ffprobe", "img2webp"} {
		fakeTool(t, dir, n, "")
	}
	t.Setenv("PATH", dir)
	if _, info := findLoopTools(); !info.OK || len(info.Missing) != 0 {
		t.Errorf("info = %+v", info)
	}
}

func probeWith(t *testing.T, json, clipName string) (ClipInfo, error) {
	t.Helper()
	dir := t.TempDir()
	fakeTool(t, dir, "ffprobe", json)
	clip := filepath.Join(t.TempDir(), clipName)
	if err := os.WriteFile(clip, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return probeClip(context.Background(), LoopTools{FFprobe: filepath.Join(dir, "ffprobe")}, clip)
}

// needsShell skips a test that runs a fakeTool, which is a /bin/sh script.
func needsShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs a fake ffprobe, which is a shell script")
	}
}

const probe5s = `{"streams":[{"width":1072,"height":1928,"r_frame_rate":"24/1","avg_frame_rate":"24/1"}],"format":{"duration":"5.041667"}}`

func TestProbeReadsClip(t *testing.T) {
	needsShell(t)
	info, err := probeWith(t, probe5s, "clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if info.W != 1072 || info.H != 1928 || info.SrcFPS != 24 || info.FPS != 24 || info.Frames != 121 {
		t.Errorf("info = %+v", info)
	}
}

func TestProbeCapsAnalysisFPSAt30(t *testing.T) {
	needsShell(t)
	info, err := probeWith(t, strings.ReplaceAll(probe5s, "24/1", "60/1"), "clip.mov")
	if err != nil {
		t.Fatal(err)
	}
	if info.SrcFPS != 60 || info.FPS != 30 {
		t.Errorf("fps src %v used %v, want 60/30", info.SrcFPS, info.FPS)
	}
}

func TestProbeRefusesLongClip(t *testing.T) {
	needsShell(t)
	_, err := probeWith(t, strings.Replace(probe5s, "5.041667", "61", 1), "clip.mp4")
	if err == nil || !strings.Contains(err.Error(), "60 s") {
		t.Errorf("err = %v, want a 60 s refusal", err)
	}
}

func TestProbeRefusesUnknownExtension(t *testing.T) {
	_, err := probeWith(t, probe5s, "clip.avi")
	if err == nil {
		t.Error("an .avi must be refused")
	}
}

func realTools(t *testing.T) LoopTools {
	t.Helper()
	tools, info := findLoopTools()
	if tools.FFmpeg == "" || tools.FFprobe == "" {
		t.Skipf("ffmpeg not installed: %+v", info)
	}
	return tools
}

// testClip renders an ffmpeg test pattern clip into a temp dir.
func testClip(t *testing.T, tools LoopTools, seconds, fps string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "src.mp4")
	cmd := exec.Command(tools.FFmpeg, "-v", "error", "-f", "lavfi", "-i",
		"testsrc=size=320x180:rate="+fps, "-t", seconds, "-pix_fmt", "yuv420p", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making test clip: %v %s", err, b)
	}
	return out
}

func TestDecodeRealClip(t *testing.T) {
	tools := realTools(t)
	clip := testClip(t, tools, "1", "24")
	info, err := probeClip(context.Background(), tools, clip)
	if err != nil {
		t.Fatal(err)
	}
	w, h := scaledSize(info, 96)
	if w != 96 || h != 54 {
		t.Fatalf("scaled size %dx%d, want 96x54", w, h)
	}
	f, err := decodeClip(context.Background(), tools, clip, info.FPS, 0, 0, "", w, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Pix) != 24 || f.W != 96 || f.H != 54 || len(f.Pix[0]) != 96*54*3 {
		t.Errorf("decoded %d frames of %dx%d (%d bytes)", len(f.Pix), f.W, f.H, len(f.Pix[0]))
	}
}

func TestDecodeWindow(t *testing.T) {
	tools := realTools(t)
	clip := testClip(t, tools, "2", "24")
	info, _ := probeClip(context.Background(), tools, clip)
	f, err := decodeClip(context.Background(), tools, clip, info.FPS, 0.5, 0.5, "", 32, 18)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Pix) != 12 {
		t.Errorf("a 0.5 s window at 24 fps is 12 frames, got %d", len(f.Pix))
	}
}
