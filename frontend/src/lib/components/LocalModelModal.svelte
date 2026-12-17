<script>
  // Add a model to Ollama on this Mac (Phase D): Recommended, the Ollama
  // library (exact name) or Hugging Face (search, owner/name or a link); pick a
  // quantisation and a context size with the memory and disk check; install
  // with progress; then the check that decides where the model may be used.
  // Review 2026-12-15: every reason Install can't run sits next to it; the
  // window can be hidden while it downloads or checks; a failed check says
  // what the model can't do and offers the fix.
  import { app, openLitellmInstaller, reloadModels } from "../stores.svelte.js";
  import { LocalCandidates, LocalFit, InstallLocalModel, CancelLocalModel, QualifyLocalModel, CancelQualifyLocalModel, RemoveLocalModel, SetLocalModelContext } from "../../../wailsjs/go/main/App.js";
  import { EventsOn } from "../../../wailsjs/runtime/runtime.js";
  import { fmtGB, fmtETA, fitText, checkStepText, failLines, contextLabel, SESSION_MIN } from "../local-models.js";
  import { modalFocus, refocus } from "../modal-focus.js";
  import Busy from "./Busy.svelte";

  let tab = $state("recommended");
  let cands = $state([]);
  let repos = $state([]);
  let error = $state("");
  let notice = $state("");
  let loading = $state(false);
  let libName = $state("");
  let hfQuery = $state("");
  let picked = $state(null);     // a candidate view
  let fit = $state(null);
  let fitError = $state("");
  let ctx = $state(0);
  let phase = $state("pick");    // pick | pulling | checking | result
  let prog = $state(null);
  let result = $state(null);     // QualifyView
  let installedID = $state("");
  let needsLitellm = $state(false);
  let fitting = $state(false);    // reading a candidate's details (LocalFit)
  let removing = $state(false);
  let since = $state(0);          // when the current wait began (Busy's seconds)
  let step = $state(null);        // the running check's step (local-model:check-step)
  let fixing = $state(false);     // changing the context before testing again
  let modalEl = $state(null);
  let errEl = $state(null);
  let fitSeq = 0;                 // only the newest LocalFit lands

  function reset() {
    cands = []; repos = []; error = ""; notice = ""; picked = null; fit = null; fitError = ""; ctx = 0;
    phase = "pick"; prog = null; result = null; installedID = ""; needsLitellm = false;
    fitting = false; removing = false; step = null; fixing = false; fitSeq++;
  }

  async function list(source, q) {
    loading = true; error = ""; picked = null; fit = null; fitError = ""; fitSeq++;
    try {
      const out = (await LocalCandidates(source, q)) || [];
      if (source === "hf-search") { repos = out; cands = []; } else { cands = out; repos = []; }
    } catch (e) { error = "" + e; cands = []; repos = []; }
    loading = false;
  }

  function relist() {
    if (tab === "library") return list("library", libName.trim());
    if (tab === "hf") { const q = hfQuery.trim(); return q ? list(q.includes("/") ? "hf" : "hf-search", q) : null; }
    return list("recommended", "");
  }

  $effect(() => {
    if (!app.localAddOpen) return;
    reset();
    app.localAddHidden = false;
    tab = "recommended";
    list("recommended", "");
    const on = (name, cb) => { try { return EventsOn(name, cb); } catch { return null; } };
    const offs = [
      on("local-model:progress", (p) => { if (phase === "pulling") prog = p; }),
      on("local-model:done", (id) => { if (phase === "pulling") { installedID = id; check(id); } }),
      on("local-model:check-step", (st) => { if (st && st.id === installedID) step = st; }),
      on("local-model:error", async (e) => {
        if (phase !== "pulling") return;
        phase = "pick";
        if (String(e) === "needs-litellm") { needsLitellm = true; return; }
        if (/expired/.test(String(e))) {
          // The list lives 30 minutes; load it again rather than dead-end.
          await relist();
          notice = "The list had expired, so it was loaded again. Pick the model again.";
          return;
        }
        error = "" + e;
      }),
    ];
    return () => offs.forEach((off) => off && off());
  });

  // The one-line status shown while the window is hidden.
  $effect(() => {
    if (!app.localAddOpen) { app.localAddStatus = ""; return; }
    const name = picked?.name || "the model";
    app.localAddStatus =
      phase === "pulling" ? (prog?.total ? `Installing ${name}: ${fmtGB(prog.done)} of ${fmtGB(prog.total)}` : `Installing ${name}: starting…`) :
      phase === "checking" ? `${name}: ${checkStepText(step)}` :
      phase === "result" ? (result?.roles?.length ? `${name} is ready.` : `${name} didn't pass its check.`) : "";
  });

  // After a phase change the focused button is gone: focus the main one.
  $effect(() => { phase; if (modalEl) refocus(modalEl); });
  // An error lands next to the buttons; bring it into view.
  $effect(() => { if ((error || notice) && errEl) errEl.scrollIntoView({ block: "nearest" }); });

  function setTab(t) { tab = t; reset(); if (t === "recommended") list("recommended", ""); }

  function hfGo() {
    const q = hfQuery.trim();
    if (!q) return;
    list(q.includes("/") ? "hf" : "hf-search", q);
  }

  async function pick(c) {
    const mine = ++fitSeq;
    picked = c; fit = null; fitError = ""; error = ""; notice = ""; fitting = true;
    try {
      const f = await LocalFit(c.token, 8192);
      if (mine !== fitSeq) return;
      const want = f.defaultSession || f.defaultHelper || f.contexts?.[0]?.tokens || 8192;
      const g = want === 8192 ? f : await LocalFit(c.token, want);
      if (mine !== fitSeq) return;
      ctx = want; fit = g;
    } catch (e) { if (mine === fitSeq) fitError = "" + e; }
    if (mine === fitSeq) fitting = false;
  }

  async function changeCtx(v) {
    const mine = ++fitSeq;
    ctx = Number(v);
    fitting = true; fitError = "";
    try { const f = await LocalFit(picked.token, ctx); if (mine === fitSeq) fit = f; }
    catch (e) { if (mine === fitSeq) fitError = "" + e; }
    if (mine === fitSeq) fitting = false;
  }

  const size = $derived(fit?.size || picked?.size || 0);
  const usable = $derived(!fit || ctx >= SESSION_MIN || fit.vision);
  // Why Install can't run, said next to it (null: it can).
  const blockReason = $derived.by(() => {
    if (!picked) return null;
    if (fitting) return "";
    if (picked.gated) return "Commander can't download gated repos yet.";
    if (picked.split) return "Ollama doesn't support models split into several files.";
    if (!fit) return fitError ? `Couldn't read the model's details: ${fitError}` : "";
    if (fit.platform === "intel") return "Local models need an Apple Silicon Mac.";
    if (fit.diskFree > 0 && !fit.diskOk) return `Not enough disk space: it needs ${fmtGB(fit.diskNeed)} and ${fmtGB(fit.diskFree)} is free.`;
    if (fit.known && !fit.fits) return "Too big for this Mac's memory at this context. Pick a smaller context or a smaller model.";
    if (!usable) return `At this size it can't be used for anything: sessions need ${SESSION_MIN.toLocaleString("en-US")} tokens or more, and it has no vision to be an image helper.`;
    return null;
  });
  const blocked = $derived(blockReason !== null);
  const sessionRoom = $derived(!fit || !fit.known || (fit.contexts || []).some((c) => c.tokens >= SESSION_MIN && c.fits));

  function install() {
    error = ""; notice = ""; needsLitellm = false; prog = null; phase = "pulling"; since = Date.now();
    InstallLocalModel(picked.token, ctx);
  }

  async function check(id) {
    phase = "checking"; step = null; since = Date.now();
    try { result = await QualifyLocalModel(id); } catch (e) { error = "" + e; result = null; }
    phase = "result";
    reloadModels();
  }

  // A model set up with too little context can get more without downloading
  // it again (it's a setting sent with each request), then be tested again.
  const canGrow = $derived(!!(result && /installed with \d+ tokens of context/.test(result.fail || "") &&
    (fit?.contexts || []).some((c) => c.tokens === SESSION_MIN && c.fits)));
  async function growAndRecheck() {
    fixing = true;
    try { await SetLocalModelContext(installedID, SESSION_MIN); ctx = SESSION_MIN; await check(installedID); }
    catch (e) { error = "" + e; }
    fixing = false;
  }

  async function removeFailed() {
    removing = true;
    try {
      const v = await RemoveLocalModel(installedID, true);
      if (v?.error) error = v.error; else { await reloadModels(); app.localAddOpen = false; }
    } catch (e) { error = "" + e; }
    removing = false;
  }

  // While it downloads or checks, closing hides the window; the work goes on
  // and its status shows in Providers and Capabilities.
  function close() {
    if (phase === "pulling" || phase === "checking") { app.localAddHidden = true; return; }
    app.localAddOpen = false;
  }
  // The check can be stopped (a slow or hung model); the model then stays
  // "Not checked yet" and can be tested later from Capabilities.
  function cancelCheck() { CancelQualifyLocalModel(); }
  const roleName = { session: "Sessions", helper: "Image helper" };
  const date = (u) => (u ? new Date(u * 1000).toISOString().slice(0, 10) : "");
</script>

{#if app.localAddOpen && !app.localAddHidden}
  <div class="backdrop" onclick={close} aria-hidden="true"></div>
  <div class="modal" role="dialog" aria-modal="true" aria-label="Add a model to this Mac" tabindex="-1" data-testid="local-add"
    bind:this={modalEl} use:modalFocus={{ onEscape: close }}>
    <h2>Add a model to this Mac</h2>
    {#if phase === "pick"}
      <div class="tabs" role="tablist">
        <button role="tab" aria-selected={tab === "recommended"} data-testid="local-tab-recommended" onclick={() => setTab("recommended")}>Recommended</button>
        <button role="tab" aria-selected={tab === "library"} data-testid="local-tab-library" onclick={() => setTab("library")}>Ollama library</button>
        <button role="tab" aria-selected={tab === "hf"} data-testid="local-tab-hf" onclick={() => setTab("hf")}>Hugging Face</button>
      </div>
      {#if tab === "library"}
        <div class="row">
          <input data-testid="local-lib-name" placeholder="exact name, e.g. gemma3:4b" bind:value={libName}
            onkeydown={(e) => e.key === "Enter" && list("library", libName.trim())} />
          <button data-testid="local-lib-go" onclick={() => list("library", libName.trim())}>Look up</button>
        </div>
      {:else if tab === "hf"}
        <div class="row">
          <input data-testid="local-hf-query" placeholder="search, owner/name or a huggingface.co link" bind:value={hfQuery}
            onkeydown={(e) => e.key === "Enter" && hfGo()} />
          <button data-testid="local-hf-go" onclick={hfGo}>Search</button>
        </div>
      {:else if !loading && !cands.length && !error}
        <p class="dim">No recommendations for this Mac yet. Try the Ollama library or Hugging Face.</p>
      {/if}
      {#if loading}<Busy testid="local-list-busy" label={tab === "recommended" ? "Loading recommendations…" : tab === "hf" ? "Searching Hugging Face…" : "Looking it up in Ollama's library…"} />{/if}
      {#each repos as r (r.name)}
        <button class="cand" data-testid="local-repo-{r.name}" onclick={() => list("hf", r.name)}>
          <span class="nm">{r.name}</span>
          <span class="meta">{r.downloads} downloads{#if r.updated} · updated {date(r.updated)}{/if}{#if r.gated} · Gated{/if}</span>
        </button>
      {/each}
      {#each cands as c (c.token)}
        <button class="cand" class:on={picked?.token === c.token} data-testid="local-cand-{c.name}"
          disabled={c.gated || c.split} onclick={() => pick(c)}>
          <span class="nm">{c.name}{#if c.installed} · installed{/if}</span>
          <span class="meta">{fmtGB(c.size)}{#if c.license} · {c.license}{/if}{#if c.downloads} · {c.downloads} downloads{/if}{#if c.updated} · updated {date(c.updated)}{/if}{#if c.why} · {c.why}{/if}</span>
          {#if c.gated}<span class="warn">Gated: Commander can't download gated repos yet</span>{/if}
          {#if c.split}<span class="warn">Split files aren't supported by Ollama</span>{/if}
        </button>
      {/each}
      {#if picked && fitting}<Busy testid="local-fit-busy" label="Reading the model's details (size, memory, context)…" />{/if}
      {#if picked && fit}
        <div class="fit">
          <label>Context
            <select data-testid="local-ctx" value={String(ctx)} disabled={fitting} onchange={(e) => changeCtx(e.target.value)}>
              {#each fit.contexts || [] as ch (ch.tokens)}
                <option value={String(ch.tokens)}>{contextLabel(ch, fit.vision)}</option>
              {/each}
            </select>
          </label>
          <p data-testid="local-fit">{fitText(fit)}</p>
          {#if fit.diskFree > 0}<p class="dim" data-testid="local-disk">Disk: needs {fmtGB(fit.diskNeed)}, {fmtGB(fit.diskFree)} free{fit.diskOk ? "" : " (not enough)"}</p>{/if}
          <p class="dim" data-testid="local-vision">Reads images: {fit.vision ? "yes" : "no"}</p>
          {#if !sessionRoom && fit.vision}
            <p class="warn" data-testid="local-no-session-room">This Mac doesn't have the memory to use it for sessions ({SESSION_MIN.toLocaleString("en-US")} tokens or more). It can still describe images.</p>
          {:else if ctx < SESSION_MIN && fit.vision}
            <p class="warn" data-testid="local-helper-only">At this size it can only describe images. Pick {SESSION_MIN.toLocaleString("en-US")} tokens or more to use it for sessions too.</p>
          {/if}
        </div>
      {/if}
      {#if needsLitellm}
        <div class="needs" data-testid="local-needs-litellm">
          <p>Commander needs one more component, LiteLLM, to run and test local models.</p>
          <button onclick={() => { app.localAddOpen = false; openLitellmInstaller(); }}>Install LiteLLM first</button>
        </div>
      {/if}
      {#if picked && fit}
        <p class="dim small" data-testid="local-verify-note">Commander checks the download against what it was shown. Some newer models are checked by Ollama itself instead, and their final size can differ.</p>
      {/if}
      <div bind:this={errEl}>
        {#if notice}<p class="warn" data-testid="local-add-notice">{notice}</p>{/if}
        {#if error}<p class="err" data-testid="local-add-error">{error}</p>{/if}
        {#if blockReason}
          <p class="warn" data-testid="local-install-blocked">Can't install: {blockReason}
            {#if fitError && !fit}<button class="link" data-testid="local-fit-retry" onclick={() => pick(picked)}>Try again</button>{/if}</p>
        {/if}
      </div>
      <div class="actions">
        <button class="ghost" data-testid="local-add-close" onclick={close}>Close</button>
        <button class="go" data-testid="local-install-model" disabled={blocked} onclick={install}>Install ({fmtGB(size)})</button>
      </div>
    {:else if phase === "pulling"}
      <p data-testid="local-pull-progress">
        {#if prog?.total}{fmtGB(prog.done)} of {fmtGB(prog.total)}{#if prog.bytesPerSec} · {fmtGB(prog.bytesPerSec)}/s{/if}{#if prog.eta} · {fmtETA(prog.eta)}{/if}{:else}<Busy inline testid="local-pull-busy" label="Starting the download…" {since} />{/if}
      </p>
      {#if prog?.total && prog.done >= prog.total}<Busy testid="local-finish-busy" label="Downloaded. Ollama is verifying and setting it up…" />{/if}
      {#if prog?.total}
        <progress data-testid="local-pull-bar" max={prog.total} value={prog.done || 0}></progress>
      {:else}
        <progress data-testid="local-pull-bar"></progress>
      {/if}
      <p class="dim">Cancelling keeps what's downloaded; installing again resumes where it stopped. Hiding this window keeps it going.</p>
      <div class="actions">
        <button data-testid="local-pull-cancel" onclick={CancelLocalModel}>Cancel download</button>
        <button class="go" data-autofocus data-testid="local-add-hide" onclick={close}>Hide (keeps downloading)</button>
      </div>
    {:else if phase === "checking"}
      <div data-testid="local-checking"><Busy testid="local-check-busy" label={checkStepText(step)} {since} /></div>
      <p class="dim">It's asked to use a tool and, if it can see images, to read a test image. This can take a few minutes on a slow Mac.</p>
      <div class="actions">
        <button data-testid="local-check-cancel" onclick={cancelCheck}>Cancel the test</button>
        <button class="go" data-autofocus data-testid="local-add-hide" onclick={close}>Hide (keeps testing)</button>
      </div>
    {:else}
      {#if !result && error}
        <p class="err" data-testid="local-check-error">{error}</p>
        <p class="dim">You can test it later in Capabilities → Models on this Mac.</p>
        <div class="actions"><button class="go" data-autofocus data-testid="local-add-close" onclick={close}>Done</button></div>
      {:else if result?.roles?.length}
        <p data-testid="local-roles">Ready for: {result.roles.map((r) => roleName[r] || r).join(" and ")}.</p>
        <div class="actions"><button class="go" data-autofocus data-testid="local-add-close" onclick={close}>Done</button></div>
      {:else}
        <div class="fail" data-testid="local-fail">
          <p class="err">It didn't pass its test, so Commander won't use it yet.</p>
          <ul>{#each failLines(result?.fail || error) as l (l)}<li>{l}</li>{/each}</ul>
        </div>
        {#if error}<p class="err" data-testid="local-add-error">{error}</p>{/if}
        {#if fixing}<Busy testid="local-grow-busy" label="Giving it more room, then testing again…" />{/if}
        {#if removing}<Busy testid="local-remove-busy" label="Removing…" />{/if}
        <div class="actions">
          <button class="danger" data-testid="local-remove-failed" disabled={removing || fixing} onclick={removeFailed}>Remove and free {fmtGB(size)}</button>
          <span class="sp"></span>
          <button class="ghost" data-testid="local-add-close" disabled={removing || fixing} onclick={close}>Keep it</button>
          {#if canGrow}
            <button class="go" data-autofocus data-testid="local-grow" disabled={removing || fixing} onclick={growAndRecheck}>Use {SESSION_MIN.toLocaleString("en-US")} tokens and test again</button>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 8%; left: 50%; transform: translateX(-50%);
    width: min(640px, 94vw); max-height: 84vh; overflow-y: auto; z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
  }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; }
  p { margin: 0; font-size: var(--fs-1); }
  .dim { color: var(--text-1); }
  .small { font-size: var(--fs-0); }
  .err { color: var(--crit); }
  .warn { color: var(--warn); font-size: var(--fs-1); }
  .tabs { display: flex; gap: var(--sp-1); }
  .tabs button[aria-selected="true"] { border-color: var(--accent); color: var(--text-0); background: var(--surface-3, var(--surface-2)); font-weight: 600; }
  .row { display: flex; gap: var(--sp-1); }
  input, select { flex: 1; min-width: 0; background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 6px 8px; }
  .cand { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: left; }
  .cand.on { border-color: var(--accent); }
  .cand:disabled { opacity: 0.6; cursor: default; }
  .nm { color: var(--text-0); }
  .meta { color: var(--text-1); font-size: var(--fs-0); }
  .fit { display: flex; flex-direction: column; gap: 4px; border-top: 1px solid var(--border-0); padding-top: var(--sp-2); }
  .fit label { display: flex; gap: var(--sp-2); align-items: center; font-size: var(--fs-1); }
  .needs { border: 1px solid var(--warn); border-radius: var(--r-2); padding: 8px; display: flex; flex-direction: column; gap: 6px; }
  .fail ul { margin: 4px 0 0; padding-left: 18px; font-size: var(--fs-1); color: var(--text-0); }
  progress { width: 100%; }
  .actions { display: flex; justify-content: flex-end; align-items: center; gap: var(--sp-2); margin-top: var(--sp-2); }
  .sp { flex: 1; }
  button { background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1); }
  button:disabled { opacity: 0.5; cursor: default; }
  .ghost { background: none; }
  .go { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
  .danger { color: var(--crit); border-color: var(--crit); background: none; }
  .link { background: none; border: 0; padding: 0 0 0 6px; color: var(--accent); text-decoration: underline; }
</style>
