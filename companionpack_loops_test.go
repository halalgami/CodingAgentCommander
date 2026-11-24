package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loopPack writes a pack folder holding an idle still plus the given extra
// files, with manifest as the manifest.json text.
func loopPack(t *testing.T, manifest string, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "idle.png"), testPNG(t, 8, 8, 10, false), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const workingLoopManifest = `{"schema":1,"name":"l","canvas":{"w":8,"h":8,"scale":1},
 "slots":{"idle":[{"file":"idle.png"}]},
 "loops":{"slots":{"working":{"motion":"loop-working.webp","poster":"loop-working.png"}}}}`

func workingLoopFiles(t *testing.T) map[string][]byte {
	return map[string][]byte{
		"loop-working.webp": fakeWebp,
		"loop-working.png":  testPNG(t, 8, 8, 40, false),
	}
}

func mustContentID(t *testing.T, path string) string {
	t.Helper()
	id, err := packContentID(path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLoopsBlockLoadsWithContentIDs(t *testing.T) {
	dir := loopPack(t, workingLoopManifest, workingLoopFiles(t))
	p, ids := loadPack(dir)
	if p.Loops == nil {
		t.Fatalf("no loops loaded; warnings %v", p.Warnings)
	}
	l, ok := p.Loops.Slots["working"]
	if !ok {
		t.Fatalf("working loop missing: %+v", p.Loops)
	}
	if want := mustContentID(t, filepath.Join(dir, "loop-working.webp")); l.MotionID != want {
		t.Errorf("motion id %q, want content id %q", l.MotionID, want)
	}
	if want := mustContentID(t, filepath.Join(dir, "loop-working.png")); l.PosterID != want {
		t.Errorf("poster id %q, want content id %q", l.PosterID, want)
	}
	if ids[l.MotionID] == "" || ids[l.PosterID] == "" {
		t.Errorf("loop ids not servable: %v", ids)
	}
	if p.Loops.Blend != "oval" {
		t.Errorf("blend %q, want oval by default", p.Loops.Blend)
	}
}

func TestLoopsResavedFileChangesID(t *testing.T) {
	dir := loopPack(t, workingLoopManifest, workingLoopFiles(t))
	p1, _ := loadPack(dir)
	if err := os.WriteFile(filepath.Join(dir, "loop-working.webp"), []byte("RIFF\x10\x00\x00\x00WEBPVP8 another loop"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2, _ := loadPack(dir)
	if p1.Loops.Slots["working"].MotionID == p2.Loops.Slots["working"].MotionID {
		t.Error("a re-saved loop must get a new id, or WebKit serves the cached old one")
	}
}

func TestLoopsOnlySlotSynthesizesVariant(t *testing.T) {
	manifest := `{"schema":1,"name":"l","canvas":{"w":8,"h":8,"scale":1},"slots":{},
	 "loops":{"slots":{"idle":{"motion":"loop-idle.webp","poster":"loop-idle.png"}}}}`
	dir := loopPack(t, manifest, map[string][]byte{
		"loop-idle.webp": fakeWebp,
		"loop-idle.png":  testPNG(t, 8, 8, 70, false),
	})
	p, _ := loadPack(dir)
	if hasWarning(p.Warnings, "required `idle`") {
		t.Errorf("a loops-only idle must satisfy the idle requirement: %v", p.Warnings)
	}
	vs := p.Slots["idle"]
	if len(vs) != 1 || vs[0].ID != p.Loops.Slots["idle"].PosterID || vs[0].File != "loop-idle.png" {
		t.Fatalf("want one synthesized idle variant on the poster, got %+v", vs)
	}
}

func TestLoopsUnknownSlotWarns(t *testing.T) {
	manifest := `{"schema":1,"name":"l","canvas":{"w":8,"h":8,"scale":1},"slots":{"idle":[{"file":"idle.png"}]},
	 "loops":{"slots":{"bg_idle":{"motion":"a.webp","poster":"a.png"},"dance":{"motion":"a.webp","poster":"a.png"}}}}`
	dir := loopPack(t, manifest, map[string][]byte{"a.webp": fakeWebp, "a.png": testPNG(t, 8, 8, 1, false)})
	p, _ := loadPack(dir)
	if !hasWarning(p.Warnings, "bg_idle") || !hasWarning(p.Warnings, "dance") {
		t.Errorf("want warnings naming bg_idle and dance, got %v", p.Warnings)
	}
	if p.Loops != nil && len(p.Loops.Slots) != 0 {
		t.Errorf("unknown slots must be skipped: %+v", p.Loops.Slots)
	}
}

func TestLoopsBlendDefaultsToOval(t *testing.T) {
	for _, tc := range []struct {
		blend, want string
		warn        bool
	}{
		{`"none"`, "none", false},
		{`"oval"`, "oval", false},
		{`"zigzag"`, "oval", true},
	} {
		m := strings.Replace(workingLoopManifest, `"loops":{`, `"loops":{"blend":`+tc.blend+`,`, 1)
		p, _ := loadPack(loopPack(t, m, workingLoopFiles(t)))
		if p.Loops == nil || p.Loops.Blend != tc.want {
			t.Errorf("blend %s: got %+v, want %s", tc.blend, p.Loops, tc.want)
		}
		if got := hasWarning(p.Warnings, "blend"); got != tc.warn {
			t.Errorf("blend %s: warning=%v, want %v (%v)", tc.blend, got, tc.warn, p.Warnings)
		}
	}
}

func TestLoopsReadSidecar(t *testing.T) {
	files := workingLoopFiles(t)
	files["_loops/working.json"] = []byte(`{"version":1,"seconds":2.4,"seam":"ok","source":"working.source.mp4"}`)
	files["_loops/working.source.mp4"] = []byte("not really a video")
	p, ids := loadPack(loopPack(t, workingLoopManifest, files))
	l := p.Loops.Slots["working"]
	if l.Seconds != 2.4 || l.Seam != "ok" || !l.HasSource {
		t.Errorf("sidecar not read: %+v", l)
	}
	for id, path := range ids {
		if strings.Contains(path, "_loops") {
			t.Errorf("_loops file %q must never be served (id %q)", path, id)
		}
	}
}

func TestLoopsUnderscoreDirNeverServed(t *testing.T) {
	manifest := `{"schema":1,"name":"l","canvas":{"w":8,"h":8,"scale":1},"slots":{"idle":[{"file":"idle.png"}]},
	 "loops":{"slots":{"working":{"motion":"_loops/x.webp","poster":"_loops/x.png"}}}}`
	dir := loopPack(t, manifest, map[string][]byte{"_loops/x.webp": fakeWebp, "_loops/x.png": testPNG(t, 8, 8, 1, false)})
	p, ids := loadPack(dir)
	if p.Loops != nil && len(p.Loops.Slots) != 0 {
		t.Errorf("a loop inside _loops/ must be refused: %+v", p.Loops.Slots)
	}
	if !hasWarning(p.Warnings, "working") {
		t.Errorf("want a warning naming the working loop, got %v", p.Warnings)
	}
	for _, path := range ids {
		if strings.Contains(path, "_loops") {
			t.Errorf("served a _loops file: %s", path)
		}
	}
}

func TestLoopsOversizeWarns(t *testing.T) {
	files := workingLoopFiles(t)
	big := make([]byte, 4<<20+1)
	copy(big, fakeWebp)
	files["loop-working.webp"] = big
	p, _ := loadPack(loopPack(t, workingLoopManifest, files))
	if !hasWarning(p.Warnings, "working", "MB") {
		t.Errorf("want a size warning for a >4 MB loop, got %v", p.Warnings)
	}
	if _, ok := p.Loops.Slots["working"]; !ok {
		t.Error("an oversize loop warns but still loads")
	}
}

func TestAnimWarnsNotRendered(t *testing.T) {
	manifest := `{"schema":1,"name":"l","canvas":{"w":8,"h":8,"scale":1},
	 "slots":{"idle":[{"file":"idle.png","anim":{"strip":"s.png","frames":4,"fps":6}}]}}`
	p, _ := loadPack(loopPack(t, manifest, map[string][]byte{"s.png": testPNG(t, 32, 8, 5, false)}))
	if !hasWarning(p.Warnings, "sprite strips are not rendered") {
		t.Errorf("want the not-rendered warning, got %v", p.Warnings)
	}
}
