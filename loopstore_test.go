package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func storePack(t *testing.T) string {
	t.Helper()
	return loopPack(t, `{
  "schema": 1,
  "name": "Store",
  "canvas": {"w": 8, "h": 8, "scale": 1},
  "slots": {"idle": [{"file": "idle.png", "focusX": 0.3}]},
  "custom": {"kept": true}
}`, nil)
}

func srcClip(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func fakeOutput(t *testing.T) LoopOutput {
	return LoopOutput{WebP: fakeWebp, Poster: testPNG(t, 8, 8, 77, false), Frames: 48, W: 8, H: 8, FPS: 24, Seconds: 2}
}

func manifestDoc(t *testing.T, dir string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func sameJSON(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func TestSaveLoopWritesPack(t *testing.T) {
	dir := storePack(t)
	before := manifestDoc(t, dir)
	s := LoopSettings{In: 17, Out: 74, Crossfade: 5, Zoom: 1, PosX: 0.5, PosY: 0.5, Speed: 1}
	if err := saveLoop(dir, "working", srcClip(t, "kling.mp4", "clip-1"), s, fakeOutput(t), "ok"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"loop-working.webp", "loop-working.png", "_loops/working.source.mp4", "_loops/working.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s not written", f)
		}
	}
	after := manifestDoc(t, dir)
	for _, k := range []string{"slots", "custom", "canvas", "name"} {
		if !sameJSON(t, before[k], after[k]) {
			t.Errorf("manifest key %q changed: %s -> %s", k, before[k], after[k])
		}
	}
	p, _ := loadPack(dir)
	l, ok := p.Loops.Slots["working"]
	if !ok || l.Seconds != 2 || l.Seam != "ok" || !l.HasSource {
		t.Fatalf("loader sees %+v (warnings %v)", l, p.Warnings)
	}
	var sc loopSidecar
	b, _ := os.ReadFile(filepath.Join(dir, "_loops/working.json"))
	if err := json.Unmarshal(b, &sc); err != nil || sc.Settings != s || sc.Version != 1 || sc.Source != "working.source.mp4" || sc.Digest == "" {
		t.Errorf("sidecar = %+v (%v)", sc, err)
	}
}

func TestSaveLoopKeepsManifestKeyOrder(t *testing.T) {
	dir := storePack(t)
	if err := saveLoop(dir, "idle", srcClip(t, "a.mp4", "a"), LoopSettings{Out: 40}, fakeOutput(t), "good"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	s := string(b)
	if !(strings.Index(s, `"schema"`) < strings.Index(s, `"name"`) &&
		strings.Index(s, `"slots"`) < strings.Index(s, `"custom"`) &&
		strings.Index(s, `"custom"`) < strings.Index(s, `"loops"`)) {
		t.Errorf("hand-authored key order not kept:\n%s", s)
	}
}

func TestSaveLoopSameSourceCopiedOnce(t *testing.T) {
	dir := storePack(t)
	src := srcClip(t, "a.mp4", "same clip")
	if err := saveLoop(dir, "idle", src, LoopSettings{Out: 40}, fakeOutput(t), "good"); err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(dir, "_loops/idle.source.mp4")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stored, old, old); err != nil {
		t.Fatal(err)
	}
	if err := saveLoop(dir, "idle", src, LoopSettings{Out: 50}, fakeOutput(t), "ok"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(stored); !fi.ModTime().Equal(old) {
		t.Error("an unchanged source was copied again")
	}
	// Re-editing passes the stored source itself back in: still no copy.
	if err := saveLoop(dir, "idle", stored, LoopSettings{Out: 45}, fakeOutput(t), "ok"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(stored); string(b) != "same clip" {
		t.Errorf("stored source corrupted: %q", b)
	}
}

func TestSaveLoopNewSourceReplacesOld(t *testing.T) {
	dir := storePack(t)
	if err := saveLoop(dir, "idle", srcClip(t, "a.mp4", "first"), LoopSettings{Out: 40}, fakeOutput(t), "good"); err != nil {
		t.Fatal(err)
	}
	if err := saveLoop(dir, "idle", srcClip(t, "b.mov", "second"), LoopSettings{Out: 40}, fakeOutput(t), "good"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "_loops/idle.source.mp4")); err == nil {
		t.Error("the old source was left behind")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "_loops/idle.source.mov")); string(b) != "second" {
		t.Errorf("new source = %q", b)
	}
}

func TestRemoveLoop(t *testing.T) {
	dir := storePack(t)
	if err := saveLoop(dir, "working", srcClip(t, "a.mp4", "a"), LoopSettings{Out: 40}, fakeOutput(t), "ok"); err != nil {
		t.Fatal(err)
	}
	if err := setLoopBlend(dir, "none"); err != nil {
		t.Fatal(err)
	}
	if err := removeLoop(dir, "working"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"loop-working.webp", "loop-working.png", "_loops/working.source.mp4", "_loops/working.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s still exists", f)
		}
	}
	var l struct {
		Blend string          `json:"blend"`
		Slots json.RawMessage `json:"slots"`
	}
	if err := json.Unmarshal(manifestDoc(t, dir)["loops"], &l); err != nil {
		t.Fatal(err)
	}
	if l.Blend != "none" || l.Slots != nil {
		t.Errorf("after removing the last loop: %+v", l)
	}
}

func TestLoopStoreRejectsBadInput(t *testing.T) {
	dir := storePack(t)
	if err := saveLoop(dir, "bg_idle", srcClip(t, "a.mp4", "a"), LoopSettings{}, fakeOutput(t), "ok"); err == nil {
		t.Error("bg_idle cannot loop")
	}
	if err := saveLoop(dir, "../x", srcClip(t, "a.mp4", "a"), LoopSettings{}, fakeOutput(t), "ok"); err == nil {
		t.Error("a path-like slot must be refused")
	}
	if err := setLoopBlend(dir, "zigzag"); err == nil {
		t.Error("blend must be oval or none")
	}
	if err := removeLoop(dir, "dance"); err == nil {
		t.Error("unknown slot must be refused")
	}
}

func TestSetLoopBlendRoundTrips(t *testing.T) {
	dir := storePack(t)
	if err := saveLoop(dir, "idle", srcClip(t, "a.mp4", "a"), LoopSettings{Out: 40}, fakeOutput(t), "ok"); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"none", "oval"} {
		if err := setLoopBlend(dir, b); err != nil {
			t.Fatal(err)
		}
		if p, _ := loadPack(dir); p.Loops.Blend != b {
			t.Errorf("blend = %q, want %q", p.Loops.Blend, b)
		}
	}
}
