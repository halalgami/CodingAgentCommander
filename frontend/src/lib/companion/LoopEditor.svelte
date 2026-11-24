<script>
  // The loop editor (spec 2026-11-21 §4.2). Go holds the session (clip,
  // analysis frames, previews); this component holds only the settings being
  // edited and mirrors what Go renders.
  import { onMount, onDestroy } from "svelte";
  import { app } from "../stores.svelte.js";
  import { loops, rateWindow, renderPreview, renderSeam, saveEditor, closeEditor } from "./loops.svelte.js";
  import { clampWindow, debounce, outputInfo, candidateLabel, RATING_LABEL } from "./loopeditor-logic.js";

  const PREVIEW_DEBOUNCE_MS = 400;

  const clip = loops.editor.clip;
  const slot = loops.editor.slot;
  const frames = clip.info.frames;
  const fps = clip.info.fps;

  let s = $state({ ...clip.settings });
  let selected = $state(clip.candidates.findIndex((c) => c.in === s.in && c.out === s.out));
  let rating = $state(selected >= 0 ? clip.candidates[selected].rating : "");
  let preview = $state(null);
  let seamID = $state("");
  let rendering = $state(false);
  let error = $state("");
  let seq = 0;
  let seamTimer = null;
  let strip = $state(null);

  // Saving renders the full loop in Go; nothing may change or close under it.
  const saving = $derived(loops.busy);
  const superseded = (e) => String(e?.message ?? e).includes("superseded");
  const blend = $derived((app.companionPack?.loops?.blend ?? "oval") === "oval");
  const shownID = $derived(seamID || preview?.id || "");

  async function render() {
    const mine = ++seq;
    rendering = true;
    try {
      const p = await renderPreview($state.snapshot(s));
      if (mine === seq) { preview = p; error = ""; }
    } catch (e) {
      if (mine === seq && !superseded(e)) error = String(e?.message ?? e);
    } finally {
      if (mine === seq) rendering = false;
    }
  }
  const scheduleRender = debounce(render, PREVIEW_DEBOUNCE_MS);

  async function rate() {
    const at = { in: s.in, out: s.out };
    try {
      const r = await rateWindow(at.in, at.out);
      if (s.in === at.in && s.out === at.out) rating = r.rating;
    } catch { /* the chip keeps its last value */ }
  }

  function setWindow(inF, outF) {
    const w = clampWindow(inF, outF, fps, s.speed, frames);
    if (w.in === s.in && w.out === s.out) return;
    s.in = w.in;
    s.out = w.out;
    selected = clip.candidates.findIndex((c) => c.in === s.in && c.out === s.out);
    if (selected >= 0) rating = clip.candidates[selected].rating;
    else rate();
    scheduleRender();
  }

  function pickCandidate(i) {
    const c = clip.candidates[i];
    selected = i;
    rating = c.rating;
    const w = clampWindow(c.in, c.out, fps, s.speed, frames);
    s.in = w.in;
    s.out = w.out;
    scheduleRender();
  }

  function changed() { scheduleRender(); }

  function handleKey(which, e) {
    const d = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    const step = e.shiftKey ? Math.round(fps / 4) : 1;
    if (which === "in") setWindow(s.in + d * step, s.out);
    else setWindow(s.in, s.out + d * step);
  }

  function frameAt(clientX) {
    const r = strip.getBoundingClientRect();
    return Math.round(((clientX - r.left) / r.width) * (frames - 1));
  }

  function drag(which, e) {
    e.preventDefault();
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    const move = (ev) => {
      const f = frameAt(ev.clientX);
      if (which === "in") setWindow(f, s.out);
      else setWindow(s.in, f);
    };
    const up = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
  }

  async function showSeam() {
    try {
      const p = await renderSeam($state.snapshot(s));
      seamID = p.id;
      clearTimeout(seamTimer);
      seamTimer = setTimeout(() => { seamID = ""; }, Math.max(1000, p.seconds * 1000 + 200));
    } catch (e) {
      if (!superseded(e)) error = String(e?.message ?? e);
    }
  }

  function cancel() {
    if (saving) return;
    scheduleRender.cancel();
    closeEditor();
  }

  function save() {
    scheduleRender.cancel();
    saveEditor($state.snapshot(s));
  }

  function onKeydown(e) {
    if (e.key === "Escape" && !saving) { e.stopPropagation(); cancel(); }
  }

  const pct = (f) => `${((f / (frames - 1)) * 100).toFixed(2)}%`;

  onMount(render);
  onDestroy(() => { scheduleRender.cancel(); clearTimeout(seamTimer); });
</script>

<svelte:window onkeydown={onKeydown} />

<div class="backdrop" aria-hidden="true"></div>
<div class="editor" role="dialog" aria-modal="true" aria-label={"Loop for " + slot} data-testid="loop-editor">
  <header>
    <h3>Loop for <span class="cap">{slot}</span></h3>
    <div class="cands">
      {#each clip.candidates as c, i (i)}
        <button class="cand" class:on={selected === i} aria-pressed={selected === i} disabled={saving}
          data-testid={"loop-cand-" + (i + 1)} onclick={() => pickCandidate(i)}>{candidateLabel(c, i)}</button>
      {/each}
    </div>
  </header>

  <div class="body">
    <div class="stage">
      {#if shownID}
        <img class="preview" class:blend data-testid="loop-preview" src={"/media/pack/" + shownID} alt="Loop preview" />
      {/if}
      {#if rendering}<div class="busy">Rendering…</div>{/if}
    </div>

    <div class="controls">
      <div class="rating-row">
        Seam <span class={"chip " + rating} data-testid="loop-rating">{RATING_LABEL[rating] ?? ""}</span>
        <button class="ghost" data-testid="loop-show-seam" disabled={saving} onclick={showSeam}>Show seam</button>
      </div>
      <label>Crossfade <span class="mono">{s.crossfade} frames</span>
        <input type="range" min="0" max="12" step="1" bind:value={s.crossfade} disabled={s.pingPong || saving}
          data-testid="loop-crossfade" oninput={changed} />
      </label>
      <label class="check">
        <input type="checkbox" bind:checked={s.pingPong} data-testid="loop-pingpong" disabled={saving} onchange={changed} />
        Ping-pong <span class="dim">play forward, then backward</span>
      </label>
      <label>Zoom <span class="mono">{s.zoom.toFixed(2)}×</span>
        <input type="range" min="1" max="3" step="0.05" bind:value={s.zoom} data-testid="loop-zoom" disabled={saving} oninput={changed} />
      </label>
      <label>Position ↔
        <input type="range" min="0" max="1" step="0.01" bind:value={s.posX} data-testid="loop-posx" disabled={saving} oninput={changed} />
      </label>
      <label>Position ↕
        <input type="range" min="0" max="1" step="0.01" bind:value={s.posY} data-testid="loop-posy" disabled={saving} oninput={changed} />
      </label>
      <label>Speed <span class="mono">{s.speed.toFixed(2)}×</span>
        <input type="range" min="0.5" max="1.5" step="0.05" bind:value={s.speed} data-testid="loop-speed" disabled={saving}
          oninput={() => { setWindow(s.in, s.out); changed(); }} />
      </label>
      <p class="mono" class:amber={preview?.overBudget} data-testid="loop-output">{outputInfo(preview)}</p>
      {#if error}<p class="err">{error}</p>{/if}
    </div>
  </div>

  <div class="strip" bind:this={strip}>
    {#each clip.filmstrip as t, i (i)}<img src={t} alt="" draggable="false" />{/each}
    <div class="window" style:left={pct(s.in)} style:width={`calc(${pct(s.out)} - ${pct(s.in)})`}></div>
    <button class="handle" style:left={pct(s.in)} role="slider" aria-label="Loop start"
      aria-valuemin="1" aria-valuemax={frames - 1} aria-valuenow={s.in} data-testid="loop-handle-in" disabled={saving}
      onkeydown={(e) => handleKey("in", e)} onpointerdown={(e) => drag("in", e)}></button>
    <button class="handle" style:left={pct(s.out)} role="slider" aria-label="Loop end"
      aria-valuemin="1" aria-valuemax={frames - 1} aria-valuenow={s.out} data-testid="loop-handle-out" disabled={saving}
      onkeydown={(e) => handleKey("out", e)} onpointerdown={(e) => drag("out", e)}></button>
  </div>
  <p class="dim">{(s.in / fps).toFixed(2)} s → {(s.out / fps).toFixed(2)} s · {((s.out - s.in) / fps / s.speed).toFixed(1)} s loop</p>

  <footer>
    <button class="ghost" data-testid="loop-cancel" disabled={saving} onclick={cancel}>Cancel</button>
    <button class="primary" data-testid="loop-save" disabled={loops.busy} onclick={save}>Save</button>
  </footer>
</div>

<style>
  .backdrop { position: fixed; inset: 0; background: rgba(0,0,0,0.55); z-index: 900; }
  .editor {
    position: fixed; inset: 5vh 8vw; z-index: 901; display: flex; flex-direction: column; gap: var(--sp-3);
    background: var(--bg-1, #15181d); border: 1px solid var(--line, #2a2f36); border-radius: 10px;
    padding: var(--sp-4); overflow: auto;
  }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: var(--sp-3); justify-content: space-between; }
  h3 { margin: 0; }
  .cap { text-transform: capitalize; }
  .cands { display: flex; gap: var(--sp-2); flex-wrap: wrap; }
  .cand { background: none; border: 1px solid var(--line, #2a2f36); color: var(--text-1); border-radius: 14px; padding: 2px 10px; }
  .cand.on { border-color: var(--accent, #6af); color: var(--accent, #6af); }
  .body { display: flex; gap: var(--sp-4); flex-wrap: wrap; }
  .stage {
    position: relative; width: 240px; min-height: 432px; flex: none; display: grid; place-items: center;
    background: var(--bg-sidebar, #0d1014); border-radius: 8px;
  }
  .preview { width: 240px; display: block; }
  .preview.blend {
    -webkit-mask-image: radial-gradient(ellipse 70% 75% at 50% 45%, #000 55%, transparent 100%);
            mask-image: radial-gradient(ellipse 70% 75% at 50% 45%, #000 55%, transparent 100%);
  }
  .busy { position: absolute; bottom: 8px; left: 0; right: 0; text-align: center; font-size: var(--fs-0); color: var(--text-2); }
  .controls { flex: 1; min-width: 240px; display: flex; flex-direction: column; gap: var(--sp-2); }
  .controls label { display: flex; flex-direction: column; gap: 2px; }
  .controls label.check { flex-direction: row; align-items: center; gap: var(--sp-2); }
  .rating-row { display: flex; align-items: center; gap: var(--sp-2); }
  .chip { font-size: var(--fs-0); padding: 1px 6px; border-radius: 8px; border: 1px solid currentColor; }
  .chip:empty { display: none; }
  .chip.good { color: var(--ok, #6c6); }
  .chip.visible { color: var(--warn, #d93); }
  .strip { position: relative; display: flex; height: 56px; border-radius: 6px; overflow: hidden; user-select: none; }
  .strip img { flex: 1; min-width: 0; height: 100%; object-fit: cover; opacity: 0.5; }
  .window { position: absolute; top: 0; bottom: 0; border: 2px solid var(--accent, #6af); background: rgba(100,170,255,0.12); pointer-events: none; }
  .handle {
    position: absolute; top: 0; bottom: 0; width: 12px; margin-left: -6px; padding: 0;
    background: var(--accent, #6af); border: 0; border-radius: 3px; cursor: ew-resize;
  }
  .handle:focus-visible { outline: 2px solid #fff; }
  footer { display: flex; justify-content: flex-end; gap: var(--sp-2); }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
  .mono { font-family: var(--font-mono, monospace); font-size: var(--fs-0); margin: 0; }
  .amber { color: var(--warn, #d93); }
  .err { color: var(--err, #d55); font-size: var(--fs-0); margin: 0; }
  .ghost { background: none; border: 0; color: var(--text-1); }
</style>
