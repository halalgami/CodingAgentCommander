package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The loop editor's bindings (spec 2026-11-21 §4.2). One editor session at a
// time, always on the ACTIVE pack. Analysis frames stay in memory for live
// seam ratings; previews are written to a temp folder and served through
// /media/pack/ under content-hash ids, like every other pack image.

const (
	loopAnalysisWidth  = 96
	loopPreviewWidth   = 240
	loopFilmstripCount = 24
	loopCandidateCount = 3
	loopDefaultFade    = 5
)

type loopEditSession struct {
	packDir    string
	slot       string
	src        string
	info       ClipInfo
	analysis   Frames
	aspect     float64
	tools      LoopTools
	previewDir string
	// served holds the one id currently served per kind (main preview, seam
	// preview); cancel holds each kind's in-flight render. Kinds never cancel
	// or replace each other: the seam preview is a separate picture, and a
	// preview must never kill a save.
	served map[renderKind]string
	cancel map[renderKind]context.CancelFunc
}

type renderKind int

const (
	renderPreview renderKind = iota
	renderSeam
	renderSave
)

// errSuperseded is returned by a render that a newer one of the same kind
// replaced; the frontend ignores it.
var errSuperseded = fmt.Errorf("superseded by a newer render")

// LoopClip is what the editor opens with.
type LoopClip struct {
	Info       ClipInfo        `json:"info"`
	Candidates []LoopCandidate `json:"candidates"`
	Filmstrip  []string        `json:"filmstrip"` // data:image/jpeg;base64 thumbnails, evenly spaced
	Settings   LoopSettings    `json:"settings"`
	Slot       string          `json:"slot"`
}

// LoopPreview describes a rendered preview, served at /media/pack/<ID>.
type LoopPreview struct {
	ID         string  `json:"id"`
	Bytes      int     `json:"bytes"`
	Frames     int     `json:"frames"`
	W          int     `json:"w"`
	H          int     `json:"h"`
	FPS        float64 `json:"fps"`
	Seconds    float64 `json:"seconds"`
	OverBudget bool    `json:"overBudget"`
}

const loopGeneratingMsg = "the pack is being generated; try again when it finishes"

// LoopToolsStatus reports whether ffmpeg and img2webp are installed.
func (a *App) LoopToolsStatus() LoopToolsInfo {
	_, info := findLoopTools()
	return info
}

// PickLoopClip opens a file dialog for a source clip. "" on cancel.
func (a *App) PickLoopClip() (string, error) {
	return wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "Choose a clip to loop",
		Filters: []wruntime.FileFilter{
			{DisplayName: "Video (*.mp4;*.mov;*.m4v;*.webm;*.gif;*.webp)", Pattern: "*.mp4;*.mov;*.m4v;*.webm;*.gif;*.webp"},
		},
	})
}

// activeLoopPack returns the active pack folder, refusing while a generator
// run holds it.
func (a *App) activeLoopPack() (string, error) {
	dir := a.GetCompanionConfig().PackPath
	if dir == "" {
		return "", fmt.Errorf("no companion pack is selected")
	}
	if a.packGenActiveFor(dir) {
		return "", fmt.Errorf(loopGeneratingMsg)
	}
	return dir, nil
}

// OpenLoopClip starts an editor session for slot of the active pack.
func (a *App) OpenLoopClip(slot, path string) (LoopClip, error) {
	return a.openLoopClip(slot, path, nil)
}

// EditLoop reopens a saved loop's source clip with its saved settings.
func (a *App) EditLoop(slot string) (LoopClip, error) {
	dir, err := a.activeLoopPack()
	if err != nil {
		return LoopClip{}, err
	}
	sc, err := readLoopSidecar(dir, slot)
	if err != nil || sc.Source == "" || sc.Source != filepath.Base(sc.Source) {
		return LoopClip{}, fmt.Errorf("the source clip for this loop is not in the pack")
	}
	s := sc.Settings.normalized()
	return a.openLoopClip(slot, filepath.Join(dir, packLoopsDir, sc.Source), &s)
}

func (a *App) openLoopClip(slot, path string, saved *LoopSettings) (LoopClip, error) {
	dir, err := a.activeLoopPack()
	if err != nil {
		return LoopClip{}, err
	}
	if !packLoopSlotAllowed(slot) {
		return LoopClip{}, fmt.Errorf("%q is not a state that can have a loop", slot)
	}
	tools, info := findLoopTools()
	if !info.OK {
		return LoopClip{}, fmt.Errorf("making loops needs %s; install with: %s", strings.Join(info.Missing, " and "), info.Hint)
	}
	ctx := context.Background()
	clip, err := probeClip(ctx, tools, path)
	if err != nil {
		return LoopClip{}, err
	}
	w, h := scaledSize(clip, loopAnalysisWidth)
	frames, err := decodeClip(ctx, tools, path, clip.FPS, 0, 0, "", w, h)
	if err != nil {
		return LoopClip{}, err
	}
	// The analysis decode is the authority on how many frames there are.
	if len(frames.Pix) < clip.Frames {
		clip.Frames = len(frames.Pix)
	}
	cands := findLoops(frames, clip.FPS, loopCandidateCount)
	var s LoopSettings
	switch {
	case saved != nil:
		s = *saved
	case len(cands) > 0:
		s = LoopSettings{In: cands[0].In, Out: cands[0].Out, Crossfade: loopDefaultFade, Zoom: 1, PosX: 0.5, PosY: 0.5, Speed: 1}
	default:
		return LoopClip{}, fmt.Errorf("the clip is too short; a loop needs at least %.1f s", loopMinSeconds)
	}

	aspect := 0.0
	if p, _ := loadPack(dir); p.Canvas.W > 0 && p.Canvas.H > 0 {
		aspect = float64(p.Canvas.W) / float64(p.Canvas.H)
	}
	previewDir, err := os.MkdirTemp("", "commander-loop-preview-*")
	if err != nil {
		return LoopClip{}, err
	}

	a.CloseLoopEditor()
	a.loopMu.Lock()
	a.loopEdit = &loopEditSession{
		packDir: dir, slot: slot, src: path, info: clip, analysis: frames,
		aspect: aspect, tools: tools, previewDir: previewDir,
	}
	a.loopMu.Unlock()

	return LoopClip{Info: clip, Candidates: cands, Filmstrip: filmstrip(frames), Settings: s.normalized(), Slot: slot}, nil
}

func filmstrip(f Frames) []string {
	out := make([]string, 0, loopFilmstripCount)
	n := len(f.Pix)
	if n == 0 {
		return out
	}
	for i := 0; i < loopFilmstripCount; i++ {
		k := int(math.Floor(float64(i) * float64(n) / loopFilmstripCount))
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, rgbImage(f.Pix[k], f.W, f.H), &jpeg.Options{Quality: 70}); err != nil {
			continue
		}
		out = append(out, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
	}
	return out
}

func (a *App) loopSession() (*loopEditSession, error) {
	a.loopMu.Lock()
	defer a.loopMu.Unlock()
	if a.loopEdit == nil {
		return nil, fmt.Errorf("no loop is being edited")
	}
	return a.loopEdit, nil
}

// RateLoopWindow scores the seam of [in, out) on the analysis frames.
func (a *App) RateLoopWindow(in, out int) (LoopCandidate, error) {
	e, err := a.loopSession()
	if err != nil {
		return LoopCandidate{}, err
	}
	n := len(e.analysis.Pix)
	if in < 1 || out <= in || out > n-1 {
		return LoopCandidate{}, fmt.Errorf("the loop's in and out points are outside the clip")
	}
	s := scoreSeam(e.analysis, in, out)
	return LoopCandidate{In: in, Out: out, InS: float64(in) / e.info.FPS, OutS: float64(out) / e.info.FPS, Score: s, Rating: rateSeam(s)}, nil
}

// beginRender cancels the in-flight render of the same kind and returns a
// context for a new one. Other kinds are left running.
func (a *App) beginRender(kind renderKind) (*loopEditSession, context.Context, error) {
	a.loopMu.Lock()
	defer a.loopMu.Unlock()
	e := a.loopEdit
	if e == nil {
		return nil, nil, fmt.Errorf("no loop is being edited")
	}
	if e.cancel == nil {
		e.cancel = map[renderKind]context.CancelFunc{}
	}
	if c := e.cancel[kind]; c != nil {
		c()
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel[kind] = cancel
	return e, ctx, nil
}

// renderErr turns a render that failed because it was cancelled into
// errSuperseded, so a killed ffmpeg never reaches the user as an error.
func renderErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errSuperseded
	}
	return err
}

// RenderLoopPreview renders the loop at display size, replacing the previous
// preview.
func (a *App) RenderLoopPreview(s LoopSettings) (LoopPreview, error) {
	e, ctx, err := a.beginRender(renderPreview)
	if err != nil {
		return LoopPreview{}, err
	}
	out, err := renderLoop(ctx, e.tools, e.src, e.info, s, e.aspect, loopPreviewWidth)
	if err != nil {
		return LoopPreview{}, renderErr(ctx, err)
	}
	return a.servePreview(ctx, e, renderPreview, out.WebP, out.Frames, out.W, out.H, out.FPS, out.OverBudget)
}

// RenderSeamPreview renders the last second of the loop followed by its first
// second, at half speed, played once — the join, slowed down.
func (a *App) RenderSeamPreview(s LoopSettings) (LoopPreview, error) {
	e, ctx, err := a.beginRender(renderSeam)
	if err != nil {
		return LoopPreview{}, err
	}
	frames, w, h, fps, err := loopFrames(ctx, e.tools, e.src, e.info, s, e.aspect, loopPreviewWidth)
	if err != nil {
		return LoopPreview{}, renderErr(ctx, err)
	}
	k := minI(int(fps), len(frames)/2)
	seam := append(append([][]byte(nil), frames[len(frames)-k:]...), frames[:k]...)
	webp, err := encodeWebP(ctx, e.tools, seam, w, h, fps/2, 1)
	if err != nil {
		return LoopPreview{}, renderErr(ctx, err)
	}
	return a.servePreview(ctx, e, renderSeam, webp, len(seam), w, h, fps/2, false)
}

func (a *App) servePreview(ctx context.Context, e *loopEditSession, kind renderKind, webp []byte, frames, w, h int, fps float64, over bool) (LoopPreview, error) {
	sum := sha256.Sum256(webp)
	id := hex.EncodeToString(sum[:])[:16]
	path := filepath.Join(e.previewDir, id+".webp")
	if err := os.WriteFile(path, webp, 0o600); err != nil {
		return LoopPreview{}, err
	}
	// Swap the served id under both locks (loopMu, then packMu — the only
	// order either is taken together), and only if this render is still the
	// newest of its kind in a live session.
	a.loopMu.Lock()
	defer a.loopMu.Unlock()
	if a.loopEdit != e || ctx.Err() != nil {
		if e.served[kind] != id && !e.servesID(id) {
			os.Remove(path)
		}
		return LoopPreview{}, errSuperseded
	}
	if e.served == nil {
		e.served = map[renderKind]string{}
	}
	old := e.served[kind]
	e.served[kind] = id
	a.packMu.Lock()
	if a.loopPreviews == nil {
		a.loopPreviews = map[string]string{}
	}
	a.loopPreviews[id] = path
	if old != "" && old != id && !e.servesID(old) {
		os.Remove(a.loopPreviews[old])
		delete(a.loopPreviews, old)
	}
	a.packMu.Unlock()

	return LoopPreview{ID: id, Bytes: len(webp), Frames: frames, W: w, H: h, FPS: fps, Seconds: float64(frames) / fps, OverBudget: over}, nil
}

// servesID reports whether any kind currently serves id (two kinds can render
// identical bytes). Callers hold loopMu.
func (e *loopEditSession) servesID(id string) bool {
	for _, v := range e.served {
		if v == id {
			return true
		}
	}
	return false
}

// SaveLoop renders the loop at full size into the active pack and returns the
// reloaded pack.
func (a *App) SaveLoop(s LoopSettings) (Pack, error) {
	if _, err := a.activeLoopPack(); err != nil {
		return Pack{}, err
	}
	e, ctx, err := a.beginRender(renderSave)
	if err != nil {
		return Pack{}, err
	}
	if a.packGenActiveFor(e.packDir) {
		return Pack{}, fmt.Errorf(loopGeneratingMsg)
	}
	s = s.normalized()
	out, err := renderLoop(ctx, e.tools, e.src, e.info, s, e.aspect, loopOutMaxWidth)
	if err != nil {
		return Pack{}, renderErr(ctx, err)
	}
	seam := ""
	if s.In >= 1 && s.Out <= len(e.analysis.Pix)-1 && s.Out > s.In {
		seam = rateSeam(scoreSeam(e.analysis, s.In, s.Out))
	}
	if err := saveLoop(e.packDir, e.slot, e.src, s, out, seam); err != nil {
		return Pack{}, err
	}
	return a.LoadCompanionPack()
}

// CloseLoopEditor ends the session: cancels any render, stops serving the
// preview and deletes the preview folder.
func (a *App) CloseLoopEditor() {
	a.loopMu.Lock()
	e := a.loopEdit
	a.loopEdit = nil
	a.loopMu.Unlock()
	if e == nil {
		return
	}
	for _, c := range e.cancel {
		c()
	}
	a.packMu.Lock()
	for _, id := range e.served {
		delete(a.loopPreviews, id)
	}
	a.packMu.Unlock()
	os.RemoveAll(e.previewDir)
}

// RemoveLoop deletes a state's loop from the active pack.
func (a *App) RemoveLoop(slot string) (Pack, error) {
	dir, err := a.activeLoopPack()
	if err != nil {
		return Pack{}, err
	}
	if err := removeLoop(dir, slot); err != nil {
		return Pack{}, err
	}
	return a.LoadCompanionPack()
}

// SetLoopBlend sets the active pack's edge blend ("oval" or "none").
func (a *App) SetLoopBlend(blend string) (Pack, error) {
	dir, err := a.activeLoopPack()
	if err != nil {
		return Pack{}, err
	}
	if err := setLoopBlend(dir, blend); err != nil {
		return Pack{}, err
	}
	return a.LoadCompanionPack()
}
