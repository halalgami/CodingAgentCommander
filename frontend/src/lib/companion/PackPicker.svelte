<script>
  // Settings → Companion → Pack (owner, 2026-11-23): every installed pack as a
  // thumbnail card, picked in place. Before this, switching packs meant going
  // through "Create a pack…", which nobody would guess.
  //
  // Stills and loops are told apart on every card: a grey stills count, a teal
  // ▶ loops count, and a card that has loops plays one (unless motion is off).
  import { onMount } from "svelte";
  import { app, companionPickPack, companionRefresh } from "../stores.svelte.js";
  import { prefs } from "../prefs.svelte.js";
  import {
    gen, refreshLibrary, selectPack, clearPack, openPackGen,
    exportPack, importPack, askDeletePack, newClipPack,
  } from "./packgen.svelte.js";

  let help = $state(false);
  // "New from clips…": an inline name field rather than a dialog.
  let clips = $state(false);
  let clipName = $state("");
  let clipBusy = $state(false);
  let clipInput = $state(null);

  function openClips() {
    clips = true; clipName = "";
    queueMicrotask(() => clipInput?.focus());
  }
  async function createClips() {
    if (!clipName.trim() || clipBusy) return;
    clipBusy = true;
    try { if (await newClipPack(clipName)) clips = false; }
    finally { clipBusy = false; }
  }
  function clipKeys(e) {
    // Escape would otherwise close the whole Settings drawer.
    if (e.key === "Escape") { e.stopPropagation(); e.preventDefault(); clips = false; }
    else if (e.key === "Enter") { e.preventDefault(); createClips(); }
  }

  const reduced =
    typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  const animate = $derived(prefs.ambientMotion && !reduced);
  const active = $derived(gen.library.find((p) => p.active) ?? null);
  const none = $derived(!app.companionCfg.packPath);

  // The library is read when the tab opens. A pack that is configured but not
  // loaded (seen live 2026-11-23: Settings showed the folder name and no
  // loops) is re-read too, so the tab heals instead of hiding the strip.
  onMount(() => {
    refreshLibrary();
    if (app.companionCfg.packPath && !app.companionPack) companionRefresh();
  });

  function openGen(tab) {
    app.drawer = null; // the generator is a non-modal panel; Settings gets out of its way
    openPackGen(tab);
  }
</script>

<div class="head">
  <span>Pack
    <button class="help" data-testid="companion-pack-help-toggle" aria-expanded={help}
      aria-label="What is a pack?" onclick={() => (help = !help)}>?</button>
  </span>
  <span class="links">
    <button class="link" data-testid="pack-import" onclick={importPack}>Import…</button>
    <span aria-hidden="true">·</span>
    <button class="link" data-testid="companion-pick-pack" onclick={() => companionPickPack().then(refreshLibrary)}>Other folder…</button>
  </span>
</div>

{#if help}
  <p class="dim help-text" data-testid="companion-pack-help">
    A pack is a folder with a <span class="mono">manifest.json</span> and portrait
    images, in <span class="mono">Commander/packs/</span>. Format:
    <span class="mono">docs/companion-pack-format.md</span>
  </p>
{/if}

{#if gen.error}<p class="err" data-testid="pack-error">{gen.error}</p>{/if}

<div class="grid" data-testid="pack-grid">
  {#each gen.library as p (p.path)}
    <button class="card" class:on={p.active} data-testid={"pack-card-" + p.folder}
      aria-pressed={p.active} title={p.path}
      onclick={() => !p.active && selectPack(p)}>
      {#if p.motion && animate}
        <img src={"/media/pack/" + p.motion} alt="" />
      {:else if p.thumb}
        <img src={"/media/pack/" + p.thumb} alt="" />
      {:else}
        <span class="ph" aria-hidden="true"></span>
      {/if}
      {#if p.active}<span class="ck" aria-hidden="true">✓</span>{/if}
      {#if p.loops}<span class="play" aria-hidden="true">▶</span>{/if}
      {#if p.warnings}<span class="warnbadge" title="{p.warnings} warning(s)">!</span>{/if}
      <span class="nm">{p.name}</span>
      <span class="chips">
        <span class="chip" data-testid="pack-stills">{p.scenes} still{p.scenes === 1 ? "" : "s"}</span>
        {#if p.loops}
          <span class="chip loop" data-testid="pack-loops"
            aria-label="{p.loops} loop{p.loops === 1 ? '' : 's'}">▶ {p.loops}</span>
        {/if}
      </span>
    </button>
  {/each}
  <button class="card" class:on={none} data-testid="companion-clear-pack"
    aria-pressed={none} onclick={() => !none && clearPack()}>
    <span class="ph empty" aria-hidden="true">∅</span>
    <span class="nm">None</span>
    <span class="chips"><span class="chip ghostchip">no figure</span></span>
  </button>
  <button class="card new" data-testid="pack-new" onclick={() => openGen("create")}>
    <span class="ph empty" aria-hidden="true">+</span>
    <span class="nm">New pack…</span>
    <span class="chips"><span class="chip ghostchip">generate</span></span>
  </button>
  <button class="card new" data-testid="pack-new-clips" aria-expanded={clips} onclick={openClips}>
    <span class="ph empty" aria-hidden="true">▶</span>
    <span class="nm">New from clips…</span>
    <span class="chips"><span class="chip ghostchip">your videos</span></span>
  </button>
</div>

{#if clips}
  <div class="clips">
    <input data-testid="pack-clips-name" bind:this={clipInput} bind:value={clipName}
      placeholder="Pack name" aria-label="New pack name" dir="auto" maxlength="80"
      onkeydown={clipKeys} />
    <button class="ghost" data-testid="pack-clips-create"
      disabled={!clipName.trim() || clipBusy} onclick={createClips}>Create</button>
    <button class="ghost" data-testid="pack-clips-cancel" onclick={() => (clips = false)}>Cancel</button>
  </div>
  <p class="dim help-text">An empty pack. Then pick each state below and use Add loop… with your own video.</p>
{/if}

{#if active}
  <div class="acts">
    <button class="ghost" data-testid="pack-edit" onclick={() => openGen("browse")}>Edit stills</button>
    <button class="ghost" data-testid="pack-export" onclick={exportPack}>Export</button>
    <button class="ghost" data-testid="pack-delete" onclick={() => askDeletePack(active)}>Delete…</button>
  </div>
{/if}

<style>
  .head { display: flex; justify-content: space-between; align-items: baseline; }
  .links { display: flex; gap: var(--sp-1, 4px); color: var(--text-2); font-size: var(--fs-0); }
  .link { background: none; border: 0; padding: 0; color: var(--text-2); font: inherit; cursor: pointer; }
  .link:hover { color: var(--text-0); text-decoration: underline; }
  .help {
    background: none; border: 1px solid var(--border-0); border-radius: 50%;
    width: 16px; height: 16px; padding: 0; font-size: 10px; line-height: 14px;
    color: var(--text-2); cursor: pointer; margin-left: 4px;
  }
  .help-text { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
  .mono { font-family: var(--font-mono, monospace); }
  .err { color: var(--danger, #e06c75); font-size: var(--fs-0); margin: 0; }
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--sp-2); }
  .card {
    display: flex; flex-direction: column; gap: 2px; min-width: 0; position: relative;
    background: var(--surface-1); border: 1px solid var(--border-0); border-radius: var(--r-1);
    padding: 4px; color: inherit; font: inherit; font-size: var(--fs-0); cursor: pointer;
    text-align: center;
  }
  .card:hover { background: var(--surface-2); }
  .card.on { border-color: var(--accent); cursor: default; }
  .card.new { border-style: dashed; }
  .card img, .ph {
    width: 100%; aspect-ratio: 3 / 4; object-fit: cover; object-position: top center;
    border-radius: 3px; display: block; background: var(--surface-2);
  }
  .ph.empty {
    display: grid; place-items: center; background: none;
    border: 1px dashed var(--border-0); color: var(--text-2); font-size: var(--fs-2);
  }
  .ck {
    position: absolute; top: 7px; left: 7px; width: 15px; height: 15px; border-radius: 50%;
    background: var(--accent); color: var(--surface-0); font-size: 10px; line-height: 15px;
  }
  .play {
    position: absolute; top: 7px; right: 7px; font-size: 9px; color: var(--loop, #6fc3b2);
    background: rgba(0, 0, 0, 0.55); border-radius: 3px; padding: 0 4px;
  }
  .warnbadge {
    position: absolute; top: 26px; left: 7px; width: 14px; height: 14px; border-radius: 50%;
    background: var(--warn, #d9a441); color: var(--surface-0); font-size: 10px; font-weight: 700;
    display: grid; place-items: center;
  }
  .nm { color: var(--text-0); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .chips { display: flex; gap: 3px; justify-content: center; flex-wrap: wrap; }
  .chip {
    font-size: 10px; padding: 0 5px; border-radius: 8px;
    border: 1px solid var(--border-0); color: var(--text-1);
  }
  .chip.loop { border-color: var(--loop, #6fc3b2); color: var(--loop, #6fc3b2); }
  .chip.ghostchip { border-color: transparent; color: var(--text-2); }
  .acts { display: flex; gap: var(--sp-2); }
  .clips { display: flex; gap: var(--sp-2); align-items: center; }
  .clips input {
    flex: 1; min-width: 0; background: var(--surface-2); color: var(--text-0);
    border: 1px solid var(--border-0); border-radius: var(--r-1); padding: 4px 8px; font: inherit;
  }
  .ghost:disabled { opacity: 0.45; cursor: default; }
  .dim { color: var(--text-2); }
  .ghost {
    background: none; border: 1px solid var(--border-0); color: var(--text-1);
    border-radius: var(--r-1); padding: 3px 8px; font: inherit; font-size: var(--fs-0); cursor: pointer;
  }
  .ghost:hover { color: var(--text-0); background: var(--surface-2); }
</style>
