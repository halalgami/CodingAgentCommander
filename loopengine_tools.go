package main

import (
	"os/exec"
	"runtime"
	"strings"
)

// The loop engine shells out to ffmpeg/ffprobe to read clips and to img2webp
// to write animated WebP. Homebrew's ffmpeg is built without libwebp, which is
// why img2webp (Homebrew `webp`) is needed even when ffmpeg is installed.
// Commander repairs the login PATH at startup (envpath.go), so LookPath sees
// what a terminal sees.

// LoopTools holds the resolved paths of the external tools.
type LoopTools struct {
	FFmpeg, FFprobe, Img2webp string
}

// LoopToolsInfo is what the Settings section shows about the tools.
type LoopToolsInfo struct {
	OK      bool     `json:"ok"`
	Missing []string `json:"missing"` // package names, e.g. ["webp"]
	Hint    string   `json:"hint"`    // the install command for those packages
}

func findLoopTools() (LoopTools, LoopToolsInfo) {
	var t LoopTools
	t.FFmpeg, _ = exec.LookPath("ffmpeg")
	t.FFprobe, _ = exec.LookPath("ffprobe")
	t.Img2webp, _ = exec.LookPath("img2webp")

	info := LoopToolsInfo{Missing: []string{}}
	if t.FFmpeg == "" || t.FFprobe == "" {
		info.Missing = append(info.Missing, "ffmpeg")
	}
	if t.Img2webp == "" {
		info.Missing = append(info.Missing, "webp")
	}
	info.OK = len(info.Missing) == 0
	if !info.OK {
		info.Hint = loopToolsHint(info.Missing)
	}
	return t, info
}

func loopToolsHint(missing []string) string {
	if runtime.GOOS == "windows" {
		ids := make([]string, 0, len(missing))
		for _, m := range missing {
			switch m {
			case "ffmpeg":
				ids = append(ids, "winget install Gyan.FFmpeg")
			case "webp":
				ids = append(ids, "winget install Google.Libwebp")
			}
		}
		return strings.Join(ids, " && ")
	}
	return "brew install " + strings.Join(missing, " ")
}
