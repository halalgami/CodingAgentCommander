package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// State loops (spec 2026-11-21): one animated loop per companion state, per
// pack. The manifest's optional top-level block is
//
//	"loops": {"blend": "oval", "slots": {"working": {"motion": "loop-working.webp", "poster": "loop-working.png"}}}
//
// The original clips and editor settings live under _loops/, which is never
// served, never exported and ignored on import. A loop's files must sit at the
// pack root so that rule is enforceable by name.

// packLoopsDir is the folder holding loop sources and editor sidecars.
const packLoopsDir = "_loops"

// packLoopMaxBytes is the per-loop size past which the loader warns. Loops
// over it still load; on a slow machine they may stutter.
const packLoopMaxBytes = 4 << 20

// PackLoop is one state's loop as the frontend sees it.
type PackLoop struct {
	Motion    string  `json:"motion"`
	Poster    string  `json:"poster"`
	MotionID  string  `json:"motionId"`
	PosterID  string  `json:"posterId"`
	Seconds   float64 `json:"seconds"`   // from _loops/<slot>.json, 0 if absent
	Seam      string  `json:"seam"`      // "good" | "ok" | "visible" | "" from the sidecar
	HasSource bool    `json:"hasSource"` // the source clip is in _loops/, so the loop can be re-edited
}

// PackLoops is the pack's loops block after validation.
type PackLoops struct {
	Blend string              `json:"blend"` // "oval" | "none"
	Slots map[string]PackLoop `json:"slots"`
}

// packLoopSlotAllowed reports whether a state may carry a loop: the six
// foreground states only, never a background slot.
func packLoopSlotAllowed(slot string) bool {
	return packSlotKnown(slot) && !strings.HasPrefix(slot, "bg_")
}

// validatePackLoops parses and validates the loops block, registers each
// loop's motion and poster under their content ids, and gives a slot that has
// a loop but no variants one synthesized variant on the loop's poster, so the
// resolver and the idle requirement need no special case.
func validatePackLoops(p *Pack, dir string, raw map[string]json.RawMessage, ids map[string]string) {
	r, ok := raw["loops"]
	if !ok {
		return
	}
	var in struct {
		Blend *string `json:"blend"`
		Slots map[string]struct {
			Motion string `json:"motion"`
			Poster string `json:"poster"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(r, &in); err != nil {
		p.warnf("loops is not valid and was ignored: %v", err)
		return
	}
	out := &PackLoops{Blend: "oval", Slots: map[string]PackLoop{}}
	if in.Blend != nil {
		switch *in.Blend {
		case "oval", "none":
			out.Blend = *in.Blend
		default:
			p.warnf("loops blend %q is not \"oval\" or \"none\"; using oval", *in.Blend)
		}
	}

	slots := make([]string, 0, len(in.Slots))
	for s := range in.Slots {
		slots = append(slots, s)
	}
	sort.Strings(slots)
	for _, slot := range slots {
		entry := in.Slots[slot]
		if !packLoopSlotAllowed(slot) {
			p.warnf("loops: %q is not a state that can loop and was ignored", slot)
			continue
		}
		label := "loop"
		motionPath, ok := resolvePackLoopFile(p, dir, slot, entry.Motion, map[string]bool{".webp": true})
		if !ok {
			continue
		}
		posterPath, ok := resolvePackLoopFile(p, dir, slot, entry.Poster, map[string]bool{".png": true, ".webp": true})
		if !ok {
			continue
		}
		motionID, err := packContentID(motionPath)
		if err != nil {
			p.warnf("slot %q %s: %q could not be read and was dropped: %v", slot, label, entry.Motion, err)
			continue
		}
		posterID, err := packContentID(posterPath)
		if err != nil {
			p.warnf("slot %q %s: %q could not be read and was dropped: %v", slot, label, entry.Poster, err)
			continue
		}
		if fi, err := os.Stat(motionPath); err == nil && fi.Size() > packLoopMaxBytes {
			p.warnf("loop for %q is %.1f MB; loops over 4 MB may stutter", slot, float64(fi.Size())/(1<<20))
		}
		ids[motionID] = motionPath
		ids[posterID] = posterPath

		l := PackLoop{Motion: entry.Motion, Poster: entry.Poster, MotionID: motionID, PosterID: posterID}
		readPackLoopSidecar(dir, slot, &l)
		out.Slots[slot] = l

		if len(p.Slots[slot]) == 0 {
			p.Slots[slot] = []PackVariant{{ID: posterID, File: entry.Poster, Weight: 1, FocusX: 0.5, StandIn: true}}
		}
	}
	p.Loops = out
}

// resolvePackLoopFile confines a loop file to the pack root (no subfolders,
// so nothing under _loops/ can ever be named) and to the given extensions,
// then applies resolvePackFile's containment and symlink checks.
func resolvePackLoopFile(p *Pack, dir, slot, file string, exts map[string]bool) (string, bool) {
	if file == "" {
		p.warnf("slot %q loop is missing a file and was dropped", slot)
		return "", false
	}
	if file != filepath.Base(file) || strings.ContainsAny(file, `/\`) || strings.HasPrefix(file, "_") || strings.HasPrefix(file, ".") {
		p.warnf("slot %q loop: %q must be a file at the top of the pack folder and was dropped", slot, file)
		return "", false
	}
	if !exts[strings.ToLower(filepath.Ext(file))] {
		p.warnf("slot %q loop: %q is the wrong file type and was dropped", slot, file)
		return "", false
	}
	return resolvePackFile(p, dir, slot, "loop", file)
}

// readPackLoopSidecar fills the editor facts the Settings rows show. A missing
// or broken sidecar is normal (an exported pack has none) and is not warned.
func readPackLoopSidecar(dir, slot string, l *PackLoop) {
	b, err := readFileLimited(filepath.Join(dir, packLoopsDir, slot+".json"), 1<<20)
	if err != nil {
		return
	}
	var sc struct {
		Seconds float64 `json:"seconds"`
		Seam    string  `json:"seam"`
		Source  string  `json:"source"`
	}
	if json.Unmarshal(b, &sc) != nil {
		return
	}
	l.Seconds = sc.Seconds
	switch sc.Seam {
	case "good", "ok", "visible":
		l.Seam = sc.Seam
	}
	if sc.Source != "" && sc.Source == filepath.Base(sc.Source) {
		if fi, err := os.Lstat(filepath.Join(dir, packLoopsDir, sc.Source)); err == nil && fi.Mode().IsRegular() {
			l.HasSource = true
		}
	}
}
