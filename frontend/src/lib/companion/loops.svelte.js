// State-loop UI state and every Wails call the Motion loops section and the
// loop editor make (spec 2026-11-21). Kept out of stores.svelte.js on purpose:
// the public mirror carries an override of that file.

import {
  LoopToolsStatus, RemoveLoop, SetLoopBlend, PickLoopClip, OpenLoopClip, EditLoop,
  RateLoopWindow, RenderLoopPreview, RenderSeamPreview, SaveLoop, CloseLoopEditor,
} from "../../../wailsjs/go/main/App.js";
import { app, toast } from "../stores.svelte.js";
import { gen } from "./packgen.svelte.js";

export const LOOP_SLOTS = ["idle", "working", "awaiting", "done", "error", "bored"];

export const loops = $state({
  /** LoopToolsStatus result; null until known (or when bindings are absent). */
  tools: null,
  /** Slot whose Remove is awaiting confirmation. */
  confirmRemove: "",
  busy: false,
  /** The open editor: { slot, clip } or null. */
  editor: null,
});

// A binding that is not wired (browser preview, tests) throws synchronously.
async function call(fn, ...args) {
  return await fn(...args);
}

function fail(e) {
  toast(String(e?.message ?? e), "error");
}

/** Apply a pack Go returned after a loop write. */
function applyPack(p) {
  if (p) {
    app.companionPack = p;
    app.companionWarnings = p.warnings ?? [];
  }
}

export async function refreshLoopTools() {
  try {
    loops.tools = await call(LoopToolsStatus);
  } catch {
    loops.tools = null;
  }
}

/** True while a generator run holds the active pack (Go is the authority). */
export function packBeingGenerated() {
  const r = gen.run;
  if (!r || r.name !== app.companionPack?.name) return false;
  return r.status === "running" || (r.hasArt && !r.saved);
}

export async function setLoopBlend(on) {
  loops.busy = true;
  try { applyPack(await call(SetLoopBlend, on ? "oval" : "none")); }
  catch (e) { fail(e); }
  finally { loops.busy = false; }
}

export async function removeLoop(slot) {
  loops.confirmRemove = "";
  loops.busy = true;
  try { applyPack(await call(RemoveLoop, slot)); }
  catch (e) { fail(e); }
  finally { loops.busy = false; }
}

export async function addLoop(slot) {
  let path = "";
  try { path = await call(PickLoopClip); } catch (e) { fail(e); return; }
  if (!path) return;
  loops.busy = true;
  try { loops.editor = { slot, clip: await call(OpenLoopClip, slot, path) }; }
  catch (e) { fail(e); }
  finally { loops.busy = false; }
}

export async function editLoop(slot) {
  loops.busy = true;
  try { loops.editor = { slot, clip: await call(EditLoop, slot) }; }
  catch (e) { fail(e); }
  finally { loops.busy = false; }
}

// --- editor calls (LoopEditor.svelte) -------------------------------------

export function rateWindow(inF, outF) { return call(RateLoopWindow, inF, outF); }
export function renderPreview(s) { return call(RenderLoopPreview, s); }
export function renderSeam(s) { return call(RenderSeamPreview, s); }

export async function saveEditor(s) {
  loops.busy = true;
  try {
    applyPack(await call(SaveLoop, s));
    await closeEditor();
  } catch (e) {
    fail(e);
  } finally {
    loops.busy = false;
  }
}

export async function closeEditor() {
  loops.editor = null;
  try { await call(CloseLoopEditor); } catch { /* bindings absent */ }
}
