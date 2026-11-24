package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Loop storage inside a pack folder (spec 2026-11-21 §5):
//
//	loop-<slot>.webp, loop-<slot>.png   rendered loop and poster (served, exported)
//	_loops/<slot>.source<ext>           the original clip (never served or exported)
//	_loops/<slot>.json                  editor sidecar: settings, source digest, facts
//
// Every write is atomic, and the manifest is edited in place keeping every
// other key, in its original order, so a hand-authored manifest survives.

type loopSidecar struct {
	Version  int          `json:"version"`
	Settings LoopSettings `json:"settings"`
	Source   string       `json:"source"` // file name under _loops/
	Digest   string       `json:"digest"` // sha256 hex of the source
	Seconds  float64      `json:"seconds"`
	Seam     string       `json:"seam"`
}

type manifestLoopEntry struct {
	Motion string `json:"motion"`
	Poster string `json:"poster"`
}

type manifestLoops struct {
	Blend string                       `json:"blend,omitempty"`
	Slots map[string]manifestLoopEntry `json:"slots,omitempty"`
}

func loopFileNames(slot string) (motion, poster string) {
	return "loop-" + slot + ".webp", "loop-" + slot + ".png"
}

func saveLoop(packDir, slot, srcPath string, s LoopSettings, out LoopOutput, seam string) error {
	if !packLoopSlotAllowed(slot) {
		return fmt.Errorf("%q is not a state that can have a loop", slot)
	}
	motion, poster := loopFileNames(slot)
	loopsDir := filepath.Join(packDir, packLoopsDir)
	if err := os.MkdirAll(loopsDir, 0o755); err != nil {
		return err
	}

	digest, err := fileDigest(srcPath)
	if err != nil {
		return fmt.Errorf("reading the source clip: %w", err)
	}
	prev, _ := readLoopSidecar(packDir, slot)
	source := slot + ".source" + strings.ToLower(filepath.Ext(srcPath))
	stored := filepath.Join(loopsDir, source)
	if prev.Digest == digest && prev.Source != "" && fileExists(filepath.Join(loopsDir, prev.Source)) {
		source = prev.Source
	} else {
		if err := copyFileAtomic(srcPath, stored); err != nil {
			return fmt.Errorf("storing the source clip: %w", err)
		}
		removeOtherSources(loopsDir, slot, source)
	}

	if err := writeFileAtomic(filepath.Join(packDir, motion), out.WebP); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(packDir, poster), out.Poster); err != nil {
		return err
	}
	sc, err := json.MarshalIndent(loopSidecar{
		Version: 1, Settings: s, Source: source, Digest: digest,
		Seconds: out.Seconds, Seam: seam,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(loopsDir, slot+".json"), append(sc, '\n')); err != nil {
		return err
	}
	return updateManifestLoops(packDir, func(l *manifestLoops) {
		if l.Slots == nil {
			l.Slots = map[string]manifestLoopEntry{}
		}
		l.Slots[slot] = manifestLoopEntry{Motion: motion, Poster: poster}
	})
}

func removeLoop(packDir, slot string) error {
	if !packLoopSlotAllowed(slot) {
		return fmt.Errorf("%q is not a state that can have a loop", slot)
	}
	if err := updateManifestLoops(packDir, func(l *manifestLoops) {
		delete(l.Slots, slot)
	}); err != nil {
		return err
	}
	motion, poster := loopFileNames(slot)
	loopsDir := filepath.Join(packDir, packLoopsDir)
	for _, p := range []string{filepath.Join(packDir, motion), filepath.Join(packDir, poster), filepath.Join(loopsDir, slot+".json")} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	removeOtherSources(loopsDir, slot, "")
	return nil
}

func setLoopBlend(packDir, blend string) error {
	if blend != "oval" && blend != "none" {
		return fmt.Errorf("blend must be \"oval\" or \"none\"")
	}
	return updateManifestLoops(packDir, func(l *manifestLoops) { l.Blend = blend })
}

// updateManifestLoops applies edit to the manifest's loops block and writes
// the manifest back with every other key unchanged and in its original order.
func updateManifestLoops(packDir string, edit func(l *manifestLoops)) error {
	path := filepath.Join(packDir, "manifest.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading the manifest: %w", err)
	}
	keys, vals, err := orderedObject(b)
	if err != nil {
		return fmt.Errorf("the manifest is not valid JSON: %w", err)
	}
	var l manifestLoops
	at := -1
	for i, k := range keys {
		if k == "loops" {
			at = i
			if err := json.Unmarshal(vals[i], &l); err != nil {
				return fmt.Errorf("the manifest's loops block is not valid: %w", err)
			}
		}
	}
	edit(&l)
	if len(l.Slots) == 0 {
		l.Slots = nil
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if at >= 0 {
		vals[at] = raw
	} else {
		keys, vals = append(keys, "loops"), append(vals, raw)
	}

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vals[i])
	}
	buf.WriteByte('}')
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, buf.Bytes(), "", "  "); err != nil {
		return err
	}
	pretty.WriteByte('\n')
	return writeFileAtomic(path, pretty.Bytes())
}

// orderedObject splits a JSON object into its keys and raw values, in order.
func orderedObject(b []byte) ([]string, []json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, nil, fmt.Errorf("not an object")
	}
	var keys []string
	var vals []json.RawMessage
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, ok := tok.(string)
		if !ok {
			return nil, nil, fmt.Errorf("bad key")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		keys, vals = append(keys, k), append(vals, v)
	}
	return keys, vals, nil
}

func readLoopSidecar(packDir, slot string) (loopSidecar, error) {
	var sc loopSidecar
	b, err := readFileLimited(filepath.Join(packDir, packLoopsDir, slot+".json"), 1<<20)
	if err != nil {
		return sc, err
	}
	err = json.Unmarshal(b, &sc)
	return sc, err
}

// removeOtherSources deletes _loops/<slot>.source.* except keep.
func removeOtherSources(loopsDir, slot, keep string) {
	matches, _ := filepath.Glob(filepath.Join(loopsDir, slot+".source.*"))
	for _, m := range matches {
		if filepath.Base(m) != keep {
			os.Remove(m)
		}
	}
}

func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyFileAtomic streams src to a temp file beside dst and renames it in.
func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
