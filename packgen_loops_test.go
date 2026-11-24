package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// addPackLoop gives a saved pack a working loop exactly as the loop editor
// will: two files at the root, a source and a sidecar under _loops/, and a
// loops block in the manifest. It returns every file's bytes by path.
func addPackLoop(t *testing.T, live, slot string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{
		"loop-" + slot + ".webp":                        fakeWebp,
		"loop-" + slot + ".png":                         testPNG(t, 8, 8, 99, false),
		filepath.Join(packLoopsDir, slot+".source.mp4"): []byte("original clip bytes"),
		filepath.Join(packLoopsDir, slot+".json"):       []byte(`{"version":1,"seconds":2.4,"seam":"ok","source":"` + slot + `.source.mp4"}`),
	}
	for name, b := range files {
		p := filepath.Join(live, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(live, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["loops"] = map[string]any{
		"blend": "none",
		"slots": map[string]any{slot: map[string]any{"motion": "loop-" + slot + ".webp", "poster": "loop-" + slot + ".png"}},
	}
	out, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return files
}

func assertLoopIntact(t *testing.T, live, slot string, files map[string][]byte) {
	t.Helper()
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(live, name))
		if err != nil {
			t.Errorf("%s lost its loops: %s is gone", filepath.Base(live), name)
			continue
		}
		if string(got) != string(want) {
			t.Errorf("%s changed", name)
		}
	}
	p, _ := loadPack(live)
	if p.Loops == nil || p.Loops.Blend != "none" {
		t.Fatalf("loops block lost or changed: %+v (warnings %v)", p.Loops, p.Warnings)
	}
	if l, ok := p.Loops.Slots[slot]; !ok || !l.HasSource || l.Seam != "ok" {
		t.Errorf("loop for %q not intact: %+v", slot, l)
	}
}

func TestRegenerationKeepsLoops(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	files := addPackLoop(t, paths.Live, "working")

	regenAndSave(t, f, "idle")

	assertLoopIntact(t, paths.Live, "working", files)
}

// Add scenes is a regeneration of a slot/condition the pack does not have yet.
func TestAddScenesKeepsLoops(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	files := addPackLoop(t, paths.Live, "working")

	if _, err := f.app.StartPackGen(regenRequest(f, PackGenSlot{Slot: "done"})); err != nil {
		t.Fatal(err)
	}
	f.waitDone(t)
	if _, err := f.app.SavePackGen(); err != nil {
		t.Fatal(err)
	}

	assertLoopIntact(t, paths.Live, "working", files)
	if p, _ := loadPack(paths.Live); len(p.Slots["done"]) == 0 {
		t.Error("the added scene is missing")
	}
}

func TestExportLeavesOutLoopSources(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	addPackLoop(t, paths.Live, "working")

	dest := filepath.Join(t.TempDir(), "out.zip")
	if err := writePackZip(paths.Live, dest); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, e := range zr.File {
		names[e.Name] = true
		if strings.Contains(e.Name, packLoopsDir) {
			t.Errorf("export contains %s; loop sources must stay out", e.Name)
		}
	}
	for _, want := range []string{"loop-working.webp", "loop-working.png", "manifest.json"} {
		if !names[want] {
			t.Errorf("export is missing %s", want)
		}
	}
	out, err := f.app.importPackZip(dest)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := loadPack(out)
	if l, ok := p.Loops.Slots["working"]; !ok || l.HasSource {
		t.Errorf("imported pack must animate but have no source: %+v", l)
	}
}

func TestImportIgnoresLoopSources(t *testing.T) {
	f := newPackGenFixture(t)
	png := string(testPNG(t, 8, 8, 1, false))
	src := zipOf(t, filepath.Join(t.TempDir(), "in.zip"), [][2]string{
		{"manifest.json", `{"schema":1,"name":"Z","canvas":{"w":8,"h":8,"scale":1},"slots":{"idle":[{"file":"idle.png"}]}}`},
		{"idle.png", png},
		{"_loops/working.json", `{"version":1}`},
		{"_loops/working.source.mp4", "clip"},
	})
	out, err := f.app.importPackZip(src)
	if err != nil {
		t.Fatalf("import must succeed and skip _loops/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, packLoopsDir)); err == nil {
		t.Error("import created a _loops folder")
	}
}

func TestPackSummaryCountsLoops(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	addPackLoop(t, paths.Live, "working")
	for _, s := range f.app.ListCompanionPacks() {
		if s.Path == paths.Live && s.Loops != 1 {
			t.Errorf("summary loops = %d, want 1", s.Loops)
		}
	}
}

// The library card animates a pack that has loops: it needs the id of one
// loop's motion file, idle first, then the states in the order Settings shows
// them, and that id must be servable even when the pack is not the active one.
func TestPackSummaryMotionPrefersIdleThenStateOrder(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	summary := func() PackSummary {
		for _, s := range f.app.ListCompanionPacks() {
			if s.Path == paths.Live {
				return s
			}
		}
		t.Fatal("pack not listed")
		return PackSummary{}
	}
	if m := summary().Motion; m != "" {
		t.Fatalf("a stills-only pack has motion %q, want empty", m)
	}

	// setLoops gives the pack a loop on each named state, each with its own
	// motion bytes so their content ids differ.
	setLoops := func(slots ...string) Pack {
		t.Helper()
		entries := map[string]any{}
		for i, slot := range slots {
			addPackLoop(t, paths.Live, slot)
			webp := append(append([]byte{}, fakeWebp...), byte(i+1))
			if err := os.WriteFile(filepath.Join(paths.Live, "loop-"+slot+".webp"), webp, 0o644); err != nil {
				t.Fatal(err)
			}
			entries[slot] = map[string]any{"motion": "loop-" + slot + ".webp", "poster": "loop-" + slot + ".png"}
		}
		mp := filepath.Join(paths.Live, "manifest.json")
		raw, err := os.ReadFile(mp)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		doc["loops"] = map[string]any{"blend": "none", "slots": entries}
		out, _ := json.MarshalIndent(doc, "", "  ")
		if err := os.WriteFile(mp, out, 0o644); err != nil {
			t.Fatal(err)
		}
		p, _ := loadPack(paths.Live)
		if len(p.Loops.Slots) != len(slots) {
			t.Fatalf("pack has %d loops, want %d: %v", len(p.Loops.Slots), len(slots), p.Warnings)
		}
		return p
	}

	p := setLoops("error", "done")
	if got, want := summary().Motion, p.Loops.Slots["done"].MotionID; got != want {
		t.Errorf("motion = %q, want done's %q (done comes before error)", got, want)
	}

	p = setLoops("error", "done", "idle")
	if got, want := summary().Motion, p.Loops.Slots["idle"].MotionID; got != want {
		t.Errorf("motion = %q, want idle's %q", got, want)
	}

	motion := summary().Motion
	f.app.packMu.Lock()
	_, ok := f.app.packLibrary[motion]
	f.app.packMu.Unlock()
	if !ok {
		t.Error("the motion id is not in the library's media map, so the card would show a broken image")
	}
}

func TestPackGenActiveFor(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f)
	paths, _ := packGenPathsFor("Test Pack")
	if f.app.packGenActiveFor(paths.Live) {
		t.Fatal("no run holds the pack after Save")
	}
	if _, err := f.app.StartPackGen(regenRequest(f, PackGenSlot{Slot: "idle"})); err != nil {
		t.Fatal(err)
	}
	f.waitDone(t)
	if !f.app.packGenActiveFor(paths.Live) {
		t.Error("an unsaved regeneration holds staging for the pack and must lock it")
	}
	if f.app.packGenActiveFor(filepath.Join(filepath.Dir(paths.Live), "other")) {
		t.Error("a run locks only its own pack")
	}
	if _, err := f.app.SavePackGen(); err != nil {
		t.Fatal(err)
	}
	if f.app.packGenActiveFor(paths.Live) {
		t.Error("Save releases the lock")
	}
}

// A state with a loop and no stills gets a stand-in variant on its poster at
// load time. Regeneration must not turn that stand-in into a real still.
func TestRegenerationDoesNotMaterializeLoopPosters(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f, PackGenSlot{Slot: "idle"}, PackGenSlot{Slot: "working"})
	paths, _ := packGenPathsFor("Test Pack")
	files := addPackLoop(t, paths.Live, "bored")

	regenAndSave(t, f, "idle")

	var doc struct {
		Slots map[string][]map[string]any `json:"slots"`
	}
	raw, _ := os.ReadFile(filepath.Join(paths.Live, "manifest.json"))
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if v, ok := doc.Slots["bored"]; ok {
		t.Errorf("regeneration wrote the loop's stand-in poster as a bored still: %v", v)
	}
	assertLoopIntact(t, paths.Live, "bored", files)
}

// Browse and the library count scenes the user made, not loop stand-ins.
func TestStandInsAreNotScenes(t *testing.T) {
	f := newPackGenFixture(t)
	saveOnePack(t, f, PackGenSlot{Slot: "idle"}, PackGenSlot{Slot: "working"})
	paths, _ := packGenPathsFor("Test Pack")
	addPackLoop(t, paths.Live, "bored")
	if _, err := f.app.LoadCompanionPack(); err != nil {
		t.Fatal(err)
	}
	b, err := f.app.BrowseCompanionPack()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range b.Variants {
		if v.Slot == "bored" {
			t.Errorf("browse lists the bored loop's stand-in as a scene: %+v", v)
		}
	}
	for _, s := range f.app.ListCompanionPacks() {
		if s.Path == paths.Live && s.Scenes != 2 {
			t.Errorf("scenes = %d, want 2", s.Scenes)
		}
	}
}
