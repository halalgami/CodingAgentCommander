package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NewClipPack creates an empty pack named name and makes it active, so the
// owner can fill it with their own loops from Settings (owner, 2026-11-23).
// Until the generator existed only "New pack…" made packs, and it needs a base
// image and paid generation; a pack made only of clips had to be smuggled in
// by exporting another pack, editing it and importing it back.
//
// The pack starts with no stills and no loops. The loader turns each loop's
// poster into its state's still, so nothing else is ever needed. Returns the
// folder name.
func (a *App) NewClipPack(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("give the pack a name")
	}
	if len([]rune(name)) > 80 {
		return "", fmt.Errorf("that name is too long")
	}
	root := companionPacksDir()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	want := name
	if _, err := packGenSlug(want); err != nil {
		want = "my-pack" // a name with no Latin letters or digits
	}
	dir, err := freePackDir(root, want)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	// The canvas matches what the loop editor makes from a portrait clip; it
	// is advisory (the sidebar fits the art), but the loader warns without one.
	m := map[string]any{
		"schema": 1,
		"name":   name,
		"canvas": map[string]any{"w": 480, "h": 864, "scale": 2, "anchor": "top-center"},
		"alpha":  false,
		"slots":  map[string]any{},
		"loops":  map[string]any{"slots": map[string]any{}},
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), append(b, '\n'), 0o644); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if _, err := a.setCompanionPack(dir); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return filepath.Base(dir), nil
}
