<script>
  // The launch panel's Profile row (spec §6.5): which capability profile a
  // routed session runs with, pre-filled per folder, with its one-line summary,
  // "Remember for this folder", and a non-blocking mismatch warning.
  import { app, loadProfiles, launchProfileFor, profileSummary } from "../stores.svelte.js";
  import Select from "./Select.svelte";

  let {
    folder = "", modelID = "", resume = false, prefix = "",
    profile = $bindable(""), remember = $bindable(false),
    onpickaws, onlaunchanyway,
  } = $props();

  const model = $derived(app.models.find((m) => m.id === modelID));
  const native = $derived(!!model && !model.routed);
  const options = $derived(app.profiles.map((v) => ({ value: v.profile.id, label: v.profile.name })));

  let summary = $state({ lines: [], mismatch: "", native: false });

  // Load once per mount: an empty answer must not re-trigger the load (it
  // would loop, assigning a fresh [] each time).
  let loaded = false;
  $effect(() => { if (!loaded) { loaded = true; if (!app.profiles.length) loadProfiles(); } });

  // Pre-fill when the folder (or new/resume) changes; the user's own pick
  // stands until then.
  let filledFor = "";
  $effect(() => {
    const key = folder.trim() + "|" + resume;
    if (!folder.trim() || key === filledFor) return;
    filledFor = key;
    launchProfileFor(folder.trim(), resume).then((id) => { if (id && filledFor === key) profile = id; });
  });

  let seq = 0;
  $effect(() => {
    const p = profile, m = modelID;
    const mine = ++seq;
    if (!p || !m) { summary = { lines: [], mismatch: "", native: false }; return; }
    profileSummary(p, m).then((s) => { if (mine === seq) summary = s; });
  });
</script>

{#if native}
  <p class="dim" data-testid="{prefix}profile-not-needed">Profile · Not needed for Claude models</p>
{:else if modelID}
  <div class="row">
    <span class="lbl">Profile</span>
    <Select testid="{prefix}profile-select" {options} bind:value={profile} placeholder="profile…" />
    {#if summary.lines?.length}
      <p class="dim summary" data-testid="{prefix}profile-summary" title={summary.lines.join("\n")}>{summary.lines[0]}</p>
    {/if}
    <label class="remember">
      <input type="checkbox" data-testid="{prefix}profile-remember" bind:checked={remember} />
      Remember for this folder
    </label>
    {#if summary.localQueueNote}
      <p class="dim" data-testid="{prefix}profile-queue-note">{summary.localQueueNote}</p>
    {/if}
    {#if summary.memoryWarning}
      <p class="memwarn" data-testid="{prefix}profile-memory-warning" role="status">{summary.memoryWarning}</p>
    {/if}
    {#if summary.mismatch}
      <div class="mismatch" data-testid="{prefix}profile-mismatch" role="status">
        <span>{summary.mismatch}</span>
        <div class="acts">
          {#if onpickaws}<button class="ghost" data-testid="{prefix}pick-aws-model" onclick={onpickaws}>Pick an AWS model</button>{/if}
          {#if onlaunchanyway}<button class="ghost" data-testid="{prefix}launch-anyway" onclick={onlaunchanyway}>Launch anyway</button>{/if}
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .row { display: flex; flex-direction: column; gap: var(--sp-1); }
  .lbl { color: var(--text-2); font-size: var(--fs-0); text-transform: uppercase; letter-spacing: 0.08em; }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
  .summary { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .remember { display: flex; align-items: center; gap: 6px; color: var(--text-1); font-size: var(--fs-0); cursor: pointer; }
  .mismatch {
    border: 1px solid var(--warn, var(--accent-dim)); border-radius: var(--r-2);
    padding: 6px 8px; font-size: var(--fs-0); color: var(--text-1);
    display: flex; flex-direction: column; gap: 6px;
  }
  .acts { display: flex; gap: var(--sp-1); }
  .memwarn { margin: 0; color: var(--warn); font-size: var(--fs-0); }
  .ghost {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 3px 8px; cursor: pointer; font-size: var(--fs-0);
  }
  .ghost:hover { color: var(--text-0); background: var(--surface-3); }
</style>
