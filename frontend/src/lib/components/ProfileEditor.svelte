<script>
  // Profile editor (wide drawer): every job, the AWS guard, per-model
  // overrides, a live summary and the folders using it. Built-ins open
  // read-only with Duplicate.
  import { untrack } from "svelte";
  import Drawer from "./Drawer.svelte";
  import { app, closeProfileEditor, saveProfileAction, deleteProfileAction, setDefaultProfileAction, openProfileEditor } from "../stores.svelte.js";
  import { jobLines, leavesChips, validate, duplicateOf } from "../profile-view.js";

  const pe = $derived(app.profileEdit);
  let draft = $state(null);
  let ack = $state(false);
  let error = $state("");
  let confirmDelete = $state(false);
  let ovModel = $state(""), ovField = $state("search"), ovValue = $state("off");

  // Copy the profile once per opening. Built locally and written untracked:
  // reading draft here while writing it would re-run this effect forever.
  $effect(() => {
    if (!pe) return;
    const d = JSON.parse(JSON.stringify(pe.profile));
    d.overrides ||= [];
    untrack(() => { draft = d; ack = false; error = ""; confirmDelete = false; });
  });

  const ro = $derived(!!pe?.builtIn);
  const isNew = $derived(!pe?.profile?.id);
  const others = $derived(app.profiles.map((v) => v.profile));
  const errors = $derived(draft ? validate(draft, others) : []);
  const guardOK = $derived(!draft || draft.awsGuard || ack);
  const helperModels = $derived((app.catalog || []).filter((m) => m.provider === draft?.imageHelper?.provider && (m.capabilities || []).includes("vision") && !m.retired));
  const routedModels = $derived((app.catalog || []).filter((m) => m.routed !== false && m.provider !== "anthropic"));
  const isDefault = $derived(app.profiles.find((v) => v.profile.id === pe?.profile?.id)?.default);

  const FIELD_VALUES = {
    search: [["off", "Off"], ["ollama", "Ollama"], ["agentcore", "AWS AgentCore"]],
    reasoning: [["off", "Off"], ["follow", "Follow effort"]],
    pdf: [["mac", "This Mac"], ["off", "Off"]],
    imageText: [["mac", "This Mac"], ["off", "Off"]],
  };
  const FIELD_NAMES = { search: "Web search", reasoning: "Reasoning", pdf: "PDFs", imageText: "Text in images" };

  function setProvider(v) {
    draft.imageHelper = { provider: v, model: "" };
  }
  function addOverride() {
    if (!ovModel) return;
    let o = draft.overrides.find((x) => x.model === ovModel);
    if (!o) { o = { model: ovModel }; draft.overrides.push(o); }
    o[ovField] = ovValue;
  }
  function overrideText(o) {
    return Object.keys(FIELD_NAMES).filter((k) => o[k] != null).map((k) => `${FIELD_NAMES[k]}: ${o[k]}`).join(", ");
  }
  async function save() {
    error = "";
    try { await saveProfileAction(draft); } catch (e) { error = "" + e; }
  }
  async function del() {
    error = "";
    try { await deleteProfileAction(draft.id); } catch (e) { error = "" + e; }
  }
</script>

{#if pe && draft}
<Drawer title={ro ? "PROFILE (BUILT-IN)" : isNew ? "NEW PROFILE" : "EDIT PROFILE"} testid="drawer-profile-editor" wide onclose={closeProfileEditor}>
  <div class="grid">
    <label>Name<input data-testid="pe-name" bind:value={draft.name} disabled={ro} /></label>

    <label>Text in images
      <select data-testid="pe-image-text" bind:value={draft.imageText} disabled={ro}>
        <option value="mac">This Mac (OCR)</option><option value="off">Off</option>
      </select>
    </label>

    <label>Understand images
      <select data-testid="pe-helper-provider" value={draft.imageHelper.provider} onchange={(e) => setProvider(e.target.value)} disabled={ro}>
        <option value="">Off</option>
        <option value="ollama-cloud">Ollama Cloud</option>
        <option value="bedrock">AWS Bedrock</option>
        <option value="local">This Mac (local model)</option>
      </select>
    </label>
    {#if draft.imageHelper.provider && draft.imageHelper.provider !== "local"}
      <label>Image model
        <select data-testid="pe-helper-model" bind:value={draft.imageHelper.model} disabled={ro}>
          <option value="">Best available</option>
          {#each helperModels as m (m.id)}<option value={m.id}>{m.label}</option>{/each}
        </select>
      </label>
    {/if}
    {#if draft.imageHelper.provider}
      <label class="check"><input type="checkbox" data-testid="pe-only-low-text" bind:checked={draft.helperOnlyLowText} disabled={ro} /> Only when the image has little text</label>
    {/if}

    <label>PDFs
      <select data-testid="pe-pdf" bind:value={draft.pdf} disabled={ro}>
        <option value="mac">This Mac</option><option value="off">Off</option>
      </select>
    </label>

    <label>Web search
      <select data-testid="pe-search" bind:value={draft.search} disabled={ro}>
        <option value="off">Off</option>
        <option value="ollama">Ollama (queries go to ollama.com)</option>
        <option value="agentcore">AWS AgentCore (stays in AWS; $7 per 1,000)</option>
      </select>
    </label>

    <label>Reasoning (Ollama models)
      <select data-testid="pe-reasoning" bind:value={draft.reasoning} disabled={ro}>
        <option value="off">Off — saves quota</option>
        <option value="follow">Follow Claude Code's effort</option>
      </select>
    </label>

    <label class="check"><input type="checkbox" data-testid="pe-guard" bind:checked={draft.awsGuard} disabled={ro} /> AWS guard: Bedrock sessions keep images and searches in AWS</label>
    {#if !draft.awsGuard}
      <div class="warn" data-testid="guard-off-warning" role="alert">
        Bedrock sessions may then send images and searches outside AWS.
        {#if !ro}<label class="check"><input type="checkbox" data-testid="pe-guard-ack" bind:checked={ack} /> I understand</label>{/if}
      </div>
    {/if}
  </div>

  <h3>Model overrides</h3>
  <ul class="ov" data-testid="pe-overrides">
    {#each draft.overrides as o, i (o.model)}
      <li><span>{o.model}: {overrideText(o)}</span>{#if !ro}<button class="ghost" onclick={() => draft.overrides.splice(i, 1)}>Remove</button>{/if}</li>
    {:else}<li class="dim">None</li>{/each}
  </ul>
  {#if !ro}
    <div class="ovadd">
      <select data-testid="pe-ov-model" bind:value={ovModel}><option value="">model…</option>{#each routedModels as m (m.id)}<option value={m.id}>{m.label}</option>{/each}</select>
      <select data-testid="pe-ov-field" bind:value={ovField} onchange={() => (ovValue = FIELD_VALUES[ovField][0][0])}>{#each Object.keys(FIELD_NAMES) as k}<option value={k}>{FIELD_NAMES[k]}</option>{/each}</select>
      <select data-testid="pe-ov-value" bind:value={ovValue}>{#each FIELD_VALUES[ovField] as [v, l]}<option value={v}>{l}</option>{/each}</select>
      <button class="ghost" data-testid="pe-add-override" onclick={addOverride}>Add</button>
    </div>
  {/if}

  <h3>What this profile does</h3>
  <ul class="summary" data-testid="pe-summary">
    {#each jobLines(draft, app.catalog) as l}<li>{l}</li>{/each}
    <li>Leaves this Mac: {leavesChips(draft).join(", ") || "nothing beyond the session's own model"}</li>
  </ul>

  <h3>Used by</h3>
  <ul class="used" data-testid="pe-used-by">
    {#each pe.folders || [] as f}<li class="mono">{f}</li>{:else}<li class="dim">No folders remember this profile yet.</li>{/each}
  </ul>

  {#if errors.length || error}<p class="err" data-testid="pe-error">{errors[0] || error}</p>{/if}

  <div class="actions">
    {#if ro}
      <button class="go" data-testid="pe-duplicate" onclick={() => openProfileEditor(duplicateOf(draft))}>Duplicate</button>
    {:else}
      {#if !isNew}
        {#if confirmDelete}
          <span class="dim">Delete “{draft.name}”?</span>
          <button class="ghost danger" data-testid="pe-delete-yes" onclick={del}>Delete</button>
          <button class="ghost" data-testid="pe-delete-no" onclick={() => (confirmDelete = false)}>Keep</button>
        {:else}
          <button class="ghost danger" data-testid="pe-delete" onclick={() => (confirmDelete = true)}>Delete</button>
        {/if}
        {#if !isDefault}<button class="ghost" data-testid="pe-set-default" onclick={() => setDefaultProfileAction(draft.id)}>Set as default</button>{/if}
      {/if}
      <span class="spacer"></span>
      <button class="ghost" data-testid="pe-cancel" onclick={closeProfileEditor}>Cancel</button>
      <button class="go" data-testid="pe-save" disabled={errors.length > 0 || !guardOK} onclick={save}>Save</button>
    {/if}
  </div>
</Drawer>
{/if}

<style>
  .grid { display: flex; flex-direction: column; gap: var(--sp-2); }
  label { display: flex; flex-direction: column; gap: 3px; color: var(--text-2); font-size: var(--fs-0); }
  label.check { flex-direction: row; align-items: center; gap: 6px; color: var(--text-1); }
  input:not([type]), select {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 5px 8px; font-size: var(--fs-1);
  }
  .warn { border: 1px solid var(--crit); border-radius: var(--r-2); padding: 6px 8px; color: var(--text-0); font-size: var(--fs-0); display: flex; flex-direction: column; gap: 4px; }
  h3 { font-size: var(--fs-0); letter-spacing: 0.08em; color: var(--text-2); margin: var(--sp-3) 0 var(--sp-1); text-transform: uppercase; }
  ul { list-style: none; margin: 0; padding: 0; font-size: var(--fs-0); color: var(--text-1); display: flex; flex-direction: column; gap: 2px; }
  .ov li { display: flex; justify-content: space-between; gap: 6px; align-items: center; }
  .ovadd { display: flex; gap: 4px; margin-top: 4px; flex-wrap: wrap; }
  .dim { color: var(--text-2); font-size: var(--fs-0); }
  .err { color: var(--crit); font-size: var(--fs-0); }
  .actions { display: flex; gap: 6px; align-items: center; margin-top: var(--sp-3); }
  .spacer { flex: 1; }
  .ghost, .go { border-radius: var(--r-2); padding: 5px 10px; cursor: pointer; font-size: var(--fs-1); }
  .ghost { background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0); }
  .ghost.danger { color: var(--crit); }
  .go { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
  .go:disabled { background: var(--accent-dim); cursor: default; }
</style>
