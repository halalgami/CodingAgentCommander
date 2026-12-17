<script>
  // The doc helper column (spec "Doc helper" → "UI"). Calls live in Go: this
  // view starts and cancels them and shows saved state. A model is called only
  // on a click here — opening a document reads saved state, nothing more.
  // root/rel are the reader's trusted pair (DocsLibrary passes them), never
  // lib.root, so a stale listing cannot aim the helper at another folder.
  import { app } from "../stores.svelte.js";
  import { prefs, setPref } from "../prefs.svelte.js";
  import { docHelperRun, docHelperCancel, docHelperState, onDocHelperDone } from "../projectdocs.js";
  import { localStartKind } from "../local-start.js";
  import { pickHelperModel, helperProviders, helperModelsFor } from "../docs.js";
  import { providerDisplayLabel } from "../modelGroups.js";
  import DocHelperResult from "./DocHelperResult.svelte";

  let { root, rel, refreshKey = 0 } = $props();

  const NONE = { summary: "", caveats: "", ask: "" };
  let view = $state(null); // DocHelperState for root::rel, or null until it lands
  let loadError = $state("");
  let errors = $state({ ...NONE });
  let starting = $state({ summary: false, caveats: false, ask: false });
  let question = $state("");
  let now = $state(0);
  let shownKey = ""; // root::rel the view and errors belong to
  let seq = 0; // stale-response guard: only the newest state request may land

  const key = $derived(root && rel ? root + "::" + rel : "");
  const msg = (e) => (typeof e === "string" ? e : e?.message ?? "" + e);

  // Model picker over app.catalog (Models()). The saved choice is the pref;
  // pickHelperModel falls back (with a note) when it is gone.
  const catalog = $derived(Array.isArray(app.catalog) ? app.catalog : []);
  const picked = $derived(pickHelperModel(catalog, prefs.docHelperModel));
  const provider = $derived(catalog.find((m) => m.id === picked.id)?.provider ?? "");
  const providers = $derived(helperProviders(catalog));
  const models = $derived(helperModelsFor(catalog, provider));

  function onProvider(e) {
    const first = helperModelsFor(catalog, e.currentTarget.value)[0];
    if (first) setPref("docHelperModel", first.id);
  }

  async function fetchState(r, rl) {
    const mine = ++seq;
    try {
      const v = await docHelperState(r, rl);
      if (mine !== seq) return;
      view = v;
      loadError = "";
      now = Math.floor(Date.now() / 1000);
    } catch (e) {
      if (mine !== seq) return;
      view = null;
      loadError = msg(e);
    }
  }

  $effect(() => {
    refreshKey;
    const k = key, r = root, rl = rel;
    if (k !== shownKey) {
      // Another document: nothing of the old one may stay on screen.
      shownKey = k;
      view = null; loadError = ""; question = "";
      errors = { ...NONE };
      starting = { summary: false, caveats: false, ask: false };
    }
    if (k) fetchState(r, rl);
    else seq++;
  });

  // A finished call is shown only if it belongs to the document on screen;
  // anything else is ignored (it was saved under its own document by Go).
  // One file can be reached by two root/rel spellings, so an event carrying
  // the id of a call this view shows running also re-fetches — but its own
  // payload (error) is only trusted for an exact root+rel match.
  // Intentionally no tracked deps: it subscribes once and reads the current
  // root/rel/key/view in the callback, so a navigation never resubscribes.
  $effect(() => onDocHelperDone((ev) => {
    if (!ev || !key) return;
    const same = ev.root === root && ev.rel === rel;
    const ownId = (view?.running ?? []).some((c) => c.id === ev.id);
    if (!same && !ownId) return;
    if (same && ev.error && ev.error !== "Cancelled" && ev.action in errors) errors[ev.action] = ev.error;
    fetchState(root, rel);
  }));

  const running = (action) => (view?.running ?? []).find((c) => c.action === action) ?? null;
  const canRun = (action) =>
    !!view && !view.tooLarge && !!picked.id && !running(action) && !starting[action];

  async function run(action) {
    if (!key || !canRun(action)) return;
    const q = action === "ask" ? question.trim() : "";
    if (action === "ask" && !q) { errors.ask = "Type a question first"; return; }
    const k = key, r = root, rl = rel;
    errors[action] = "";
    // Go clears its kept error when the run starts; hide it now, not on the
    // next state fetch.
    if (view?.errors) view.errors[action] = "";
    starting[action] = true;
    try {
      await docHelperRun(r, rl, action, picked.id, q);
      if (k !== key) return;
      if (action === "ask") question = "";
      await fetchState(r, rl);
    } catch (e) {
      const kind = localStartKind(e);
      if (kind) { app.localStart = { kind, retry: () => run(action) }; return; }
      if (k === key) errors[action] = msg(e);
    } finally {
      if (k === key) starting[action] = false;
    }
  }

  async function cancel(action, id) {
    try { await docHelperCancel(id); } catch (e) { errors[action] = msg(e); }
  }

  const stale = (rec) => !!(rec && view?.currentHash && rec.docHash !== view.currentHash);
</script>

{#snippet status(action)}
  {@const c = running(action)}
  {#if c || starting[action]}
    <p class="run">
      <span class="spin" data-testid="helper-{action}-spinner" role="status" aria-label="Running"></span>
      <span class="rtext">{action === "ask" && c?.question ? c.question : "Working…"}</span>
      {#if c}
        <button class="lnk" data-testid="helper-{action}-cancel" onclick={() => cancel(action, c.id)}>Cancel</button>
      {/if}
    </p>
  {/if}
  <!-- A live/local error wins; otherwise the error Go kept from this doc's
       last failed call of this action (view.errors), until it is re-run. -->
  {#if errors[action]}
    <p class="err" data-testid="helper-{action}-error">{errors[action]}</p>
  {:else if view?.errors?.[action]}
    <p class="err" data-testid="helper-{action}-error">{view.errors[action]}</p>
  {/if}
{/snippet}

{#snippet saved(action, title)}
  {@const rec = view?.[action]}
  {#if rec}
    <section class="res" data-testid="helper-{action}">
      <DocHelperResult {rec} {now} {title} />
      {#if stale(rec)}
        <p class="stale" data-testid="helper-stale">
          ⚠ doc changed since ·
          <button class="lnk" disabled={!canRun(action)} onclick={() => run(action)}>Regenerate</button>
        </p>
      {/if}
    </section>
  {/if}
{/snippet}

<div class="helper" data-testid="helper">
  <h6>HELPER</h6>
  <div class="pick">
    <select data-testid="helper-provider" aria-label="Provider" disabled={!providers.length} onchange={onProvider}>
      {#each providers as p (p)}
        <option value={p} selected={p === provider}>{providerDisplayLabel(p)}</option>
      {/each}
    </select>
    <select
      data-testid="helper-model" aria-label="Model" disabled={!models.length}
      onchange={(e) => setPref("docHelperModel", e.currentTarget.value)}
    >
      {#each models as m (m.id)}
        <option value={m.id} selected={m.id === picked.id}>{m.label || m.id}</option>
      {/each}
    </select>
  </div>
  {#if picked.note}<p class="note" data-testid="helper-model-note">{picked.note}</p>{/if}

  {#if !rel}
    <p class="note">Select a document.</p>
  {:else}
    {#if loadError}<p class="err">{loadError}</p>{/if}
    {#if view?.tooLarge}
      <p class="note">Too large for the helper ({view.sizeKB} KB, limit 200 KB)</p>
    {/if}
    <div class="acts">
      <button data-testid="helper-summary-run" disabled={!canRun("summary")} onclick={() => run("summary")}>Summary</button>
      <button data-testid="helper-caveats-run" disabled={!canRun("caveats")} onclick={() => run("caveats")}>Caveats</button>
    </div>

    {@render status("summary")}
    {@render saved("summary", "Summary")}
    {@render status("caveats")}
    {@render saved("caveats", "Caveats")}

    <h6>ASK</h6>
    <form class="ask" onsubmit={(e) => { e.preventDefault(); run("ask"); }}>
      <input
        data-testid="helper-ask-input" placeholder="your question…" bind:value={question}
        oninput={() => { if (errors.ask === "Type a question first") errors.ask = ""; }}
      />
      <button data-testid="helper-ask-run" type="submit" title="Ask" disabled={!canRun("ask")}>↵</button>
    </form>
    {@render status("ask")}
    {#if view?.asks?.length}
      <!-- Go keeps asks newest first. -->
      <ul class="asks" data-testid="helper-asks">
        {#each view.asks as a, i (i)}
          <li class="res"><DocHelperResult rec={a} {now} /></li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<style>
  .helper { padding: 10px 12px; display: flex; flex-direction: column; gap: 8px; font-size: var(--fs-1); }
  h6 { margin: 4px 0 0; font-size: var(--fs-0); letter-spacing: 0.08em; color: var(--text-1); font-weight: 500; }
  .pick { display: flex; gap: 6px; }
  .pick select { flex: 1; min-width: 0; }
  select, input {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-1); padding: 3px 6px; font-size: var(--fs-1);
  }
  .acts { display: flex; gap: 6px; }
  .acts button, .ask button {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-1); padding: 3px 10px; cursor: pointer; font-size: var(--fs-1);
  }
  button:disabled { opacity: 0.5; cursor: default; }
  .lnk { background: none; border: 0; padding: 0; color: var(--accent); cursor: pointer; font-size: inherit; }
  .ask { display: flex; gap: 6px; margin: 0; }
  .ask input { flex: 1; min-width: 0; }
  .note { margin: 0; color: var(--text-2); font-size: var(--fs-0); }
  .err { margin: 0; color: var(--crit); font-size: var(--fs-0); overflow-wrap: anywhere; }
  .stale { margin: 4px 0 0; color: var(--warn, var(--text-1)); font-size: var(--fs-0); }
  .run { margin: 0; display: flex; align-items: center; gap: 6px; color: var(--text-1); font-size: var(--fs-0); }
  .rtext { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .spin {
    width: 10px; height: 10px; flex: 0 0 auto; border-radius: 50%;
    border: 2px solid var(--border-0); border-top-color: var(--accent);
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
  .res { border-top: 1px solid var(--border-0); padding-top: 6px; }
  .asks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
</style>
