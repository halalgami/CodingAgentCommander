<script>
  // Settings → Companion → "What plays per state" (owner, 2026-11-23): one
  // tile per state of the active pack, telling a loop (teal edge, ▶) from a
  // still (plain) from nothing yet (+). Clicking a tile opens its detail row
  // underneath, which carries what the old per-state rows did: length, seam
  // rating, Edit, Remove, Add loop.
  import { onMount } from "svelte";
  import { app } from "../stores.svelte.js";
  import { prefs } from "../prefs.svelte.js";
  import {
    loops, LOOP_SLOTS, refreshLoopTools, packBeingGenerated,
    setLoopBlend, removeLoop, addLoop, editLoop,
  } from "./loops.svelte.js";

  const SEAM = { good: "Good", ok: "OK", visible: "Visible" };
  // Read once, like the sidebar figure does.
  const reduced =
    typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

  onMount(refreshLoopTools);

  const pack = $derived(app.companionPack);
  const slotLoops = $derived(pack?.loops?.slots ?? {});
  const locked = $derived(packBeingGenerated());
  const toolsMissing = $derived(loops.tools && !loops.tools.ok);
  const canMake = $derived(!locked && !toolsMissing && !loops.busy);
  const blendOn = $derived((pack?.loops?.blend ?? "oval") === "oval");
  const animate = $derived(prefs.ambientMotion && !reduced);

  // A still is a real scene; a stand-in poster (a loop-only state) is not.
  function still(slot) {
    return (pack?.slots?.[slot] ?? []).find((v) => !v.standIn) ?? null;
  }
  function kind(slot) {
    if (slotLoops[slot]) return "loop";
    return still(slot) ? "still" : "none";
  }

  let picked = $state("");
  const selected = $derived(
    picked || LOOP_SLOTS.find((s) => slotLoops[s]) || "idle",
  );

  function emptyText(slot) {
    return still(slot) ? "No loop — shows the still image" : "No loop — shows idle";
  }
</script>

<section class="loops" data-testid="motion-loops" aria-label="What plays per state">
  <h4>What plays per state <span class="dim">· {pack?.name}</span></h4>
  {#if locked}
    <p class="dim">Pack is being generated</p>
  {/if}
  {#if toolsMissing}
    <p class="warn" data-testid="loops-tools-missing">Making loops needs {loops.tools.missing.join(" and ")}. Install with: {loops.tools.hint}</p>
  {/if}

  <div class="strip" role="group" aria-label="States">
    {#each LOOP_SLOTS as slot (slot)}
      {@const k = kind(slot)}
      {@const l = slotLoops[slot]}
      <button class="tile" class:on={selected === slot} data-kind={k}
        data-testid={"loops-tile-" + slot} aria-pressed={selected === slot}
        aria-label={slot + ": " + (k === "loop" ? "loop" : k === "still" ? "still image" : "nothing yet")}
        onclick={() => { picked = slot; loops.confirmRemove = ""; }}>
        {#if k === "loop"}
          <img src={"/media/pack/" + (animate ? l.motionId : l.posterId)} alt="" />
          <span class="play" aria-hidden="true">▶</span>
        {:else if k === "still"}
          <img src={"/media/pack/" + still(slot).id} alt="" />
        {:else}
          <span class="add" aria-hidden="true">+</span>
        {/if}
        <span class="name">{slot}</span>
      </button>
    {/each}
  </div>

  {#key selected}
    {@const slot = selected}
    {@const l = slotLoops[slot]}
    <div class="lrow" data-testid={"loops-row-" + slot}>
      <span class="state">{slot}</span>
      {#if loops.confirmRemove === slot}
        <span class="dim grow">Remove the {slot} loop and its source clip?</span>
        <button class="danger" data-testid={"loops-remove-yes-" + slot} onclick={() => removeLoop(slot)}>Remove</button>
        <button class="ghost" data-testid={"loops-remove-keep-" + slot} onclick={() => (loops.confirmRemove = "")}>Keep</button>
      {:else if l}
        <span class="grow mono">▶ loop {l.seconds ? "· " + l.seconds.toFixed(1) + " s" : ""}</span>
        {#if SEAM[l.seam]}<span class={"chip " + l.seam}>{SEAM[l.seam]}</span>{/if}
        <button class="ghost" data-testid={"loops-edit-" + slot}
          disabled={!canMake || !l.hasSource}
          title={l.hasSource ? "" : "The source clip isn't in this pack"}
          onclick={() => editLoop(slot)}>Edit</button>
        <button class="ghost" data-testid={"loops-remove-" + slot}
          disabled={locked || loops.busy}
          onclick={() => { picked = slot; loops.confirmRemove = slot; }}>Remove</button>
      {:else}
        <span class="dim grow">{emptyText(slot)}</span>
        <button class="ghost" data-testid={"loops-add-" + slot}
          disabled={!canMake} onclick={() => addLoop(slot)}>Add loop…</button>
      {/if}
    </div>
  {/key}

  <label class="check">
    <input type="checkbox" data-testid="loops-blend" checked={blendOn}
      disabled={locked || loops.busy}
      onchange={(e) => setLoopBlend(e.target.checked)} />
    Blend edges into background
  </label>
</section>

<style>
  .loops { display: flex; flex-direction: column; gap: var(--sp-2); --loop: #6fc3b2; }
  h4 { margin: var(--sp-2) 0 0; font-size: var(--fs-1); }
  .strip { display: grid; grid-template-columns: repeat(6, 1fr); gap: var(--sp-1, 4px); }
  .tile {
    display: flex; flex-direction: column; align-items: stretch; gap: 2px;
    background: none; border: 1px solid transparent; border-radius: var(--r-1);
    padding: 2px; color: var(--text-1); font: inherit; font-size: var(--fs-0);
    cursor: pointer; position: relative; min-width: 0;
  }
  .tile.on { border-color: var(--accent); }
  .tile img, .tile .add {
    width: 100%; aspect-ratio: 3 / 5; object-fit: cover; object-position: top center;
    border-radius: 3px; display: block; background: var(--surface-2);
  }
  .tile[data-kind="loop"] img { outline: 1.5px solid var(--loop); outline-offset: 1px; }
  .tile .add {
    border: 1px dashed var(--border-0); background: none; color: var(--text-2);
    display: grid; place-items: center; font-size: var(--fs-2);
  }
  .play {
    position: absolute; right: 5px; top: 5px; font-size: 9px; color: var(--loop);
    background: rgba(0, 0, 0, 0.55); border-radius: 3px; padding: 0 3px;
  }
  .name { text-align: center; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .lrow { display: flex; align-items: center; gap: var(--sp-2); min-height: 32px; }
  .state { width: 5.5em; text-transform: capitalize; }
  .grow { flex: 1; min-width: 0; }
  .chip { font-size: var(--fs-0); padding: 1px 6px; border-radius: 8px; border: 1px solid currentColor; }
  .chip.good { color: var(--ok, #6c6); }
  .chip.ok { color: var(--text-1); }
  .chip.visible { color: var(--warn, #d93); }
  .check { display: flex; align-items: center; gap: var(--sp-2); }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; font-weight: normal; }
  .warn { color: var(--warn, #d93); font-size: var(--fs-0); margin: 0; }
  .mono { font-family: var(--font-mono, monospace); font-size: var(--fs-0); }
  .ghost { background: none; border: 0; color: var(--text-1); }
  .ghost:disabled { opacity: 0.4; }
  .danger { background: none; border: 1px solid var(--err, #d55); color: var(--err, #d55); border-radius: 4px; }
</style>
