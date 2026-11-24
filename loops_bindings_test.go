package main

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func mediaStatus(a *App, id string) int {
	w := httptest.NewRecorder()
	a.servePackMedia(w, httptest.NewRequest("GET", mediaPackPrefix+id, nil))
	return w.Code
}

// loopEditorFixture is a saved, active pack plus a real 3 s test clip.
func loopEditorFixture(t *testing.T) (*packGenFixture, string) {
	t.Helper()
	tools := realTools(t)
	if tools.Img2webp == "" {
		t.Skip("img2webp not installed")
	}
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	return f, testClip(t, tools, "3", "24")
}

func TestLoopEditorOpenPreviewSave(t *testing.T) {
	f, clip := loopEditorFixture(t)
	a := f.app
	t.Cleanup(a.CloseLoopEditor)

	c, err := a.OpenLoopClip("working", clip)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Candidates) != 3 || len(c.Filmstrip) != 24 || c.Slot != "working" {
		t.Fatalf("clip: %d candidates, %d thumbs, slot %q", len(c.Candidates), len(c.Filmstrip), c.Slot)
	}
	if !strings.HasPrefix(c.Filmstrip[0], "data:image/jpeg;base64,") {
		t.Errorf("thumb is not a data URL: %.40s", c.Filmstrip[0])
	}
	if c.Settings.In != c.Candidates[0].In || c.Settings.Out != c.Candidates[0].Out || c.Settings.Crossfade != 5 || c.Settings.Speed != 1 {
		t.Errorf("default settings %+v not seeded from candidate #1", c.Settings)
	}

	r, err := a.RateLoopWindow(c.Settings.In, c.Settings.Out)
	if err != nil || r.Rating == "" {
		t.Errorf("rate: %+v %v", r, err)
	}

	p1, err := a.RenderLoopPreview(c.Settings)
	if err != nil {
		t.Fatal(err)
	}
	if p1.W != 240 && p1.W > 240 {
		t.Errorf("preview width %d, want ≤ 240", p1.W)
	}
	if mediaStatus(a, p1.ID) != 200 {
		t.Fatal("preview not served")
	}
	s2 := c.Settings
	s2.Crossfade = 0
	p2, err := a.RenderLoopPreview(s2)
	if err != nil {
		t.Fatal(err)
	}
	if p2.ID == p1.ID || mediaStatus(a, p1.ID) != 404 || mediaStatus(a, p2.ID) != 200 {
		t.Error("a new preview must replace the old one")
	}

	sp, err := a.RenderSeamPreview(c.Settings)
	if err != nil {
		t.Fatal(err)
	}
	if want := int(2 * sp.FPS * 2); sp.Frames != want && sp.Frames > want {
		t.Errorf("seam preview %d frames at %v fps", sp.Frames, sp.FPS)
	}

	pack, err := a.SaveLoop(c.Settings)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := pack.Loops.Slots["working"]
	if !ok || !l.HasSource || l.Seam == "" || l.Seconds <= 0 {
		t.Fatalf("saved loop %+v (warnings %v)", l, pack.Warnings)
	}
	if mediaStatus(a, l.MotionID) != 200 {
		t.Error("the saved loop is not served from the active pack")
	}

	dir := a.loopEdit.previewDir
	a.CloseLoopEditor()
	if _, err := os.Stat(dir); err == nil {
		t.Error("closing the editor must delete the preview folder")
	}
	if mediaStatus(a, p2.ID) != 404 {
		t.Error("closing the editor must stop serving previews")
	}
}

func TestEditLoopReopensSavedSource(t *testing.T) {
	f, clip := loopEditorFixture(t)
	a := f.app
	t.Cleanup(a.CloseLoopEditor)
	c, err := a.OpenLoopClip("idle", clip)
	if err != nil {
		t.Fatal(err)
	}
	s := c.Settings
	s.Crossfade = 3
	s.Zoom = 1.5
	if _, err := a.SaveLoop(s); err != nil {
		t.Fatal(err)
	}
	a.CloseLoopEditor()

	e, err := a.EditLoop("idle")
	if err != nil {
		t.Fatal(err)
	}
	if e.Settings != s.normalized() {
		t.Errorf("reopened settings %+v, want %+v", e.Settings, s.normalized())
	}
	if len(e.Candidates) == 0 {
		t.Error("reopening still offers candidates")
	}
}

func TestLoopWritesRefusedWhileGenerating(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	if _, err := f.app.StartPackGen(regenRequest(f, PackGenSlot{Slot: "idle"})); err != nil {
		t.Fatal(err)
	}
	f.waitDone(t)
	for name, call := range map[string]func() error{
		"remove": func() error { _, err := f.app.RemoveLoop("working"); return err },
		"blend":  func() error { _, err := f.app.SetLoopBlend("none"); return err },
		"open":   func() error { _, err := f.app.OpenLoopClip("working", "/nope.mp4"); return err },
		"save":   func() error { _, err := f.app.SaveLoop(LoopSettings{}); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "being generated") {
			t.Errorf("%s while generating: err = %v", name, err)
		}
	}
}

func TestOpenLoopClipNeedsTools(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	t.Setenv("PATH", t.TempDir())
	_, err := f.app.OpenLoopClip("working", "/x.mp4")
	if err == nil || !strings.Contains(err.Error(), "install") {
		t.Errorf("err = %v, want the install hint", err)
	}
}

func TestLoopBindingsWithoutAPack(t *testing.T) {
	f := newPackGenFixture(t)
	if _, err := f.app.SetLoopBlend("none"); err == nil {
		t.Error("no active pack: must refuse")
	}
	if _, err := f.app.RenderLoopPreview(LoopSettings{}); err == nil {
		t.Error("no editor open: must refuse")
	}
	_ = context.Background()
}

// The seam preview is a separate picture: making it must neither cancel nor
// stop serving the main preview the editor goes back to.
func TestSeamPreviewKeepsMainPreview(t *testing.T) {
	f, clip := loopEditorFixture(t)
	a := f.app
	t.Cleanup(a.CloseLoopEditor)
	c, err := a.OpenLoopClip("working", clip)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.RenderLoopPreview(c.Settings)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := a.RenderSeamPreview(c.Settings)
	if err != nil {
		t.Fatal(err)
	}
	if mediaStatus(a, p.ID) != 200 || mediaStatus(a, sp.ID) != 200 {
		t.Errorf("main %d, seam %d: both must stay served", mediaStatus(a, p.ID), mediaStatus(a, sp.ID))
	}
}

// Each kind of render cancels only its own previous run: a preview never
// cancels a save, and the seam preview never cancels the main preview.
func TestRenderKindsCancelOnlyThemselves(t *testing.T) {
	a := NewApp()
	a.loopEdit = &loopEditSession{}
	_, save, err := a.beginRender(renderSave)
	if err != nil {
		t.Fatal(err)
	}
	_, prev, _ := a.beginRender(renderPreview)
	_, seam, _ := a.beginRender(renderSeam)
	if save.Err() != nil || prev.Err() != nil {
		t.Fatal("a render of another kind was cancelled")
	}
	_, prev2, _ := a.beginRender(renderPreview)
	if prev.Err() == nil || prev2.Err() != nil {
		t.Error("a new preview must cancel the previous preview only")
	}
	if save.Err() != nil || seam.Err() != nil {
		t.Error("a new preview cancelled a save or seam render")
	}
	a.CloseLoopEditor()
	if save.Err() == nil || seam.Err() == nil || prev2.Err() == nil {
		t.Error("closing the editor cancels everything")
	}
}
