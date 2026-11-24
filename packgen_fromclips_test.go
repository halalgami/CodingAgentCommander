package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// "New from clips" (owner, 2026-11-23): an empty pack the owner fills with
// their own loops, no generator and no stills.

func TestNewClipPackCreatesAnEmptyActivePack(t *testing.T) {
	f := newPackGenFixture(t)
	name, err := f.app.NewClipPack("Vaf NS")
	if err != nil {
		t.Fatal(err)
	}
	if name != "vaf-ns" {
		t.Errorf("folder = %q, want vaf-ns", name)
	}
	dir := filepath.Join(companionPacksDir(), "vaf-ns")
	if got := f.app.GetCompanionConfig().PackPath; got != dir {
		t.Errorf("active pack = %q, want %q", got, dir)
	}
	p, err := f.app.LoadCompanionPack()
	if err != nil {
		t.Fatal(err)
	}
	// The one expected warning is true: until the first loop there is no
	// idle art, and the sidebar shows its placeholder.
	if p.Name != "Vaf NS" || len(p.Slots) != 0 || len(p.Warnings) != 1 {
		t.Errorf("pack = name %q, %d slots, warnings %v", p.Name, len(p.Slots), p.Warnings)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("manifest: %v", err)
	}
}

func TestNewClipPackNeverReusesAFolder(t *testing.T) {
	f := newPackGenFixture(t)
	if _, err := f.app.NewClipPack("Vaf NS"); err != nil {
		t.Fatal(err)
	}
	name, err := f.app.NewClipPack("Vaf NS")
	if err != nil {
		t.Fatal(err)
	}
	if name != "vaf-ns-2" {
		t.Errorf("second folder = %q", name)
	}
}

func TestNewClipPackNeedsAName(t *testing.T) {
	f := newPackGenFixture(t)
	if _, err := f.app.NewClipPack("   "); err == nil {
		t.Error("blank name accepted")
	}
}

func TestNewClipPackKeepsANonLatinName(t *testing.T) {
	f := newPackGenFixture(t)
	name, err := f.app.NewClipPack("رفيقة")
	if err != nil {
		t.Fatal(err)
	}
	if name != "my-pack" {
		t.Errorf("folder = %q, want the fallback", name)
	}
	if p, _ := f.app.LoadCompanionPack(); p.Name != "رفيقة" {
		t.Errorf("display name = %q", p.Name)
	}
}

// An exported-and-reimported pack used to land in a folder named after the
// zip ("archive-3"); the folder now follows the pack's own name.
func TestImportNamesTheFolderAfterThePack(t *testing.T) {
	f := newPackGenFixture(t)
	dir := t.TempDir()
	png := string(testPNG(t, 8, 8, 1, false))
	src := zipOf(t, filepath.Join(dir, "archive-3.zip"), [][2]string{
		{"manifest.json", `{"schema":1,"name":"Vaf NS","slots":{"idle":[{"file":"idle.png"}]}}`},
		{"idle.png", png},
	})
	out, err := f.app.importPackZip(src)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(out) != "vaf-ns" {
		t.Errorf("folder = %q", filepath.Base(out))
	}
}

func TestImportFallsBackToTheZipNameWithoutAPackName(t *testing.T) {
	f := newPackGenFixture(t)
	dir := t.TempDir()
	png := string(testPNG(t, 8, 8, 1, false))
	src := zipOf(t, filepath.Join(dir, "archive-3.zip"), [][2]string{
		{"manifest.json", `{"schema":1,"slots":{"idle":[{"file":"idle.png"}]}}`},
		{"idle.png", png},
	})
	out, err := f.app.importPackZip(src)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(out) != "archive-3" {
		t.Errorf("folder = %q", filepath.Base(out))
	}
}
