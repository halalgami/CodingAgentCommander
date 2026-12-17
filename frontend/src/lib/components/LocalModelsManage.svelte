<script>
  import { onMount } from "svelte";
  // Capabilities → Models on this Mac (Phase D): each model on this Mac with its
  // size, roles, context and state; Test, Remove (says what it frees; refuses
  // while a session uses it; asks when a profile does), Check for update
  // (on click only), and Reinstall for a model removed outside Commander.
  import { app, reloadModels } from "../stores.svelte.js";
  import { QualifyLocalModel, RemoveLocalModel, CheckLocalModelUpdate, UpdateLocalModel, DiscoverLocalModels, LocalLastResult } from "../../../wailsjs/go/main/App.js";
  import { fmtGB, fmtETA, checkStepText, failLines } from "../local-models.js";
  import Busy from "./Busy.svelte";
  import { EventsOn } from "../../../wailsjs/runtime/runtime.js";

  const rows = $derived((app.catalog || []).filter((m) => m.provider === "ollama-local"));
  let busy = $state({});
  let note = $state({});
  let confirmFor = $state({});    // id → profiles that use it as their image helper
  let asking = $state({});        // id → the inline "Remove …?" row is open
  let updates = $state({});
  let discoverMsg = $state("");
  let discovering = $state(false);
  let steps = $state({});        // id → the running check's step
  let since = $state({});        // id → when its current wait began
  const busyLabel = { test: "Testing…", remove: "Removing…", check: "Checking for an update…" };
  // The last install, check or remove, kept by Go: a failure whose window
  // closed (or that nobody saw) still shows here.
  let last = $state(null);
  async function loadLast() { try { last = await LocalLastResult(); } catch { last = null; } }
  const kindName = { install: "install", check: "check", remove: "removal" };

  const roleName = { session: "Sessions", helper: "Image helper" };

  // An update or reinstall started here (UpdateLocalModel): Go downloads,
  // then tests it again itself. Its events (:updated, :update-error) are its
  // own, so an add-window install never lands here.
  let updating = $state("");   // label of the model being updated
  let updatingID = $state("");
  let prog = $state(null);
  let manageError = $state("");
  onMount(() => {
    // No Wails runtime (a plain browser): nothing to listen to.
    const on = (name, cb) => { try { return EventsOn(name, cb); } catch { return null; } };
    const offs = [
      on("local-model:progress", (p) => { if (updating) prog = p; }),
      on("local-model:updated", () => { prog = null; if (updatingID) { busy[updatingID] = "test"; since[updatingID] = Date.now(); } updating = ""; }),
      on("local-model:update-error", (e) => {
        manageError = "" + e; updating = ""; prog = null;
        if (updatingID) busy[updatingID] = "";
        updatingID = ""; loadLast();
      }),
      on("local-model:checked", async (v) => {
        busy[v.id] = ""; updatingID = "";
        note[v.id] = v.roles?.length ? "Tested again: ready for " + v.roles.map((r) => roleName[r] || r).join(" and ") : "Tested again: " + failLines(v.fail).join(" ");
        await reloadModels(); loadLast();
      }),
      on("local-model:check-step", (st) => { if (st?.id) steps[st.id] = st; }),
      // An install from the add window: show the new row here too.
      on("local-model:done", () => { loadLast(); reloadModels(); }),
      on("local-model:error", () => loadLast()),
    ];
    return () => offs.forEach((off) => off && off());
  });
  // Load once when shown. Not an effect on app.catalog: with no models at all
  // every reload assigns a new empty list, which would re-trigger the effect
  // forever.
  onMount(() => { reloadModels(); loadLast(); });

  async function test(m) {
    busy[m.id] = "test"; note[m.id] = ""; steps[m.id] = null; since[m.id] = Date.now();
    try {
      const v = await QualifyLocalModel(m.id);
      note[m.id] = v.roles?.length ? "Ready for: " + v.roles.map((r) => roleName[r] || r).join(" and ") : "Didn't pass: " + v.fail;
      await reloadModels();
    } catch (e) { note[m.id] = "" + e; }
    busy[m.id] = "";
    loadLast();
  }

  async function remove(m, force) {
    asking[m.id] = false;
    busy[m.id] = "remove"; note[m.id] = ""; since[m.id] = Date.now();
    try {
      const v = await RemoveLocalModel(m.id, !!force);
      if (v.needsConfirm) { confirmFor[m.id] = v.profiles || []; }
      else if (v.error) { note[m.id] = v.error; }
      else { confirmFor[m.id] = null; await reloadModels(); }
    } catch (e) { note[m.id] = "" + e; }
    busy[m.id] = "";
    loadLast();
  }

  async function checkUpdate(m) {
    busy[m.id] = "check"; note[m.id] = ""; since[m.id] = Date.now();
    try {
      const v = await CheckLocalModelUpdate(m.id);
      updates[m.id] = v;
      if (v.unknown) note[m.id] = "Ollama checked this model itself (a newer format), so Commander can't compare versions; download it again to update.";
      else if (!v.available) note[m.id] = "Up to date.";
    } catch (e) { note[m.id] = "" + e; }
    busy[m.id] = "";
  }

  async function pull(m, token) {
    manageError = ""; updating = m.label; updatingID = m.id; prog = null;
    busy[m.id] = "update"; since[m.id] = Date.now();
    note[m.id] = "Downloading; it keeps its roles until it's tested again.";
    try { await UpdateLocalModel(token, m.numCtx || 8192); } catch (e) { manageError = "" + e; updating = ""; busy[m.id] = ""; }
  }

  async function reinstall(m) {
    busy[m.id] = "check"; since[m.id] = Date.now();
    try { const v = await CheckLocalModelUpdate(m.id); busy[m.id] = ""; await pull(m, v.token); }
    catch (e) { note[m.id] = "" + e; busy[m.id] = ""; }
  }

  async function discover() {
    discoverMsg = ""; discovering = true;
    try { const found = await DiscoverLocalModels(); discoverMsg = `${(found || []).length} model(s) on this Mac.`; await reloadModels(); }
    catch (e) { discoverMsg = "" + e; }
    discovering = false;
  }
</script>

<div class="head">
  <button data-testid="local-add-open" onclick={() => { app.localAddOpen = true; app.localAddHidden = false; }}>Add a model…</button>
  <button class="ghost" data-testid="local-discover" disabled={discovering} onclick={discover}>Find models on this Mac</button>
</div>
{#if discovering}<Busy testid="local-discover-busy" label="Looking for models in this Mac's Ollama…" />{/if}
{#if discoverMsg}<p class="dim">{discoverMsg}</p>{/if}
{#if updating}
  <div data-testid="local-manage-progress"><Busy testid="local-update-busy" label={`Updating ${updating}: ${prog?.total ? `${fmtGB(prog.done)} of ${fmtGB(prog.total)}${prog.eta ? " · " + fmtETA(prog.eta) : ""}` : "starting…"}`} /></div>
{/if}
{#if app.localAddOpen && app.localAddHidden}
  <p class="hidden-add" data-testid="local-add-hidden">{app.localAddStatus || "Adding a model…"}
    <button class="link" data-testid="local-add-show" onclick={() => (app.localAddHidden = false)}>Show</button></p>
{/if}
{#if manageError}<p class="warn" data-testid="local-manage-error">{manageError}</p>{/if}
{#if last && last.at && !last.ok}
  <p class="warn" data-testid="local-last-fail">Last {kindName[last.kind] || last.kind} of {last.model || "a model"} failed: {last.message}
    <span class="dim">(details: ~/.local/state/commander/local-models.log)</span></p>
{/if}
<ul class="rows">
  {#each rows as m (m.id)}
    <li data-testid="local-row-{m.id}">
      <div class="top">
        <span class="nm">{m.label}</span>
        {#if m.localSize}<span class="dim">{fmtGB(m.localSize)}</span>{/if}
        {#if m.numCtx}<span class="dim">{m.numCtx.toLocaleString("en-US")} tokens</span>{/if}
      </div>
      <div class="chips">
        {#if m.missing}<span class="chip bad">Not on this Mac any more</span>
        {:else if !m.localChecked}<span class="chip">Not checked yet</span>
        {:else if m.localRoles?.length}{#each m.localRoles as r (r)}<span class="chip ok">{roleName[r] || r}</span>{/each}
        {:else}<span class="chip bad" title={failLines(m.localFail).join(" ")}>Can't be used yet{#if m.localFail}: {failLines(m.localFail)[0]}{/if}</span>{/if}
      </div>
      <div class="acts">
        {#if m.missing}
          <button data-testid="local-reinstall" disabled={!!busy[m.id]} onclick={() => reinstall(m)}>Reinstall</button>
        {:else}
          <button data-testid="local-test" disabled={!!busy[m.id]} onclick={() => test(m)}>Test</button>
          <button data-testid="local-check-update" disabled={!!busy[m.id] || !m.localSource} onclick={() => checkUpdate(m)}>Check for update</button>
          {#if updates[m.id]?.available}
            <button class="go" data-testid="local-update" onclick={() => pull(m, updates[m.id].token)}>Update ({fmtGB(updates[m.id].size)})</button>
          {:else if updates[m.id]?.unknown}
            <button data-testid="local-redownload" onclick={() => pull(m, updates[m.id].token)}>Download again ({fmtGB(updates[m.id].size)})</button>
          {/if}
        {/if}
        <button class="danger" data-testid="local-remove" disabled={!!busy[m.id]} onclick={() => (asking[m.id] = true)}>Remove…</button>
      </div>
      {#if asking[m.id]}
        <p class="confirm" data-testid="local-remove-ask"><span>Remove {m.label}?{m.localSize ? ` This frees ${fmtGB(m.localSize)}.` : ""}</span>
          <button data-testid="local-remove-cancel" onclick={() => (asking[m.id] = false)}>Cancel</button>
          <button class="danger solid" data-testid="local-remove-yes" onclick={() => remove(m, false)}>Remove</button></p>
      {/if}
      {#if confirmFor[m.id]?.length}
        <p class="warn">Used as the image helper by {confirmFor[m.id].join(", ")}.
          <button data-testid="local-remove-keep" onclick={() => (confirmFor[m.id] = null)}>Keep it</button>
          <button class="danger solid" data-testid="local-remove-confirm" onclick={() => remove(m, true)}>Remove anyway</button></p>
      {/if}
      {#if busy[m.id] && busy[m.id] !== "update"}
        <Busy testid="local-row-busy" since={since[m.id]}
          label={busy[m.id] === "test" ? checkStepText(steps[m.id]) : busyLabel[busy[m.id]] || "Working…"} />
      {/if}
      {#if note[m.id]}<p class="dim note">{note[m.id]}</p>{/if}
    </li>
  {:else}
    <li class="dim">No models on this Mac yet.</li>
  {/each}
</ul>

<style>
  .head { display: flex; gap: var(--sp-1); margin: var(--sp-1) 0; }
  .rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--sp-2); }
  li { border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 8px 10px; display: flex; flex-direction: column; gap: 4px; }
  .top { display: flex; gap: var(--sp-2); align-items: baseline; }
  .nm { color: var(--text-0); font-size: var(--fs-1); }
  .dim { color: var(--text-1); font-size: var(--fs-0); margin: 0; }
  .warn { color: var(--warn); font-size: var(--fs-0); margin: 0; }
  .chips { display: flex; gap: 4px; flex-wrap: wrap; }
  .chip { font-size: var(--fs-0); border: 1px solid var(--border-0); border-radius: 999px; padding: 1px 8px; color: var(--text-1); }
  .chip.ok { border-color: var(--ok); color: var(--ok); }
  .chip.bad { border-color: var(--warn); color: var(--warn); }
  .acts { display: flex; gap: 4px; flex-wrap: wrap; }
  button { background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 4px 8px; cursor: pointer; font-size: var(--fs-0); }
  .ghost { background: none; }
  .go { background: var(--accent); color: var(--on-accent); border: 0; }
  .danger { color: var(--crit); border-color: color-mix(in oklch, var(--crit) 55%, transparent); margin-left: auto; }
  .danger.solid { background: var(--crit); color: var(--on-accent, #fff); border-color: var(--crit); margin-left: 0; }
  .confirm { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: var(--fs-0); color: var(--text-0); margin: 0; }
  .hidden-add { font-size: var(--fs-0); color: var(--text-1); margin: 0 0 var(--sp-1); }
  .link { background: none; border: 0; padding: 0 0 0 6px; color: var(--accent); text-decoration: underline; }
  button:disabled { opacity: 0.5; cursor: default; }
</style>
