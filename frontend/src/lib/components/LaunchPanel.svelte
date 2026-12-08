<script>
  import { app, launch, pickFolder } from "../stores.svelte.js";
  import { prefs } from "../prefs.svelte.js";
  import Select from "./Select.svelte";
  import ProfileRow from "./ProfileRow.svelte";
  import { pickerGroups, toggleProviderGroup } from "../modelGroupState.svelte.js";

  let busy = $state(false);

  const selectedRouted = $derived(!!app.models.find((m) => m.id === app.selectedModel)?.routed);
  const rcWanted = $derived(prefs.rcAutoEnable);

  // "Pick an AWS model": the first Bedrock model in the catalog.
  function pickAWS() {
    const m = app.models.find((x) => x.provider === "bedrock" && x.routed);
    if (m) app.selectedModel = m.id;
  }

  async function go() {
    busy = true;
    await launch();
    busy = false;
  }
</script>

<div class="panel">
  <div class="folder">
    <input
      data-testid="folder-input"
      placeholder="/path/to/project"
      bind:value={app.folder}
    />
    <button class="ghost" data-testid="pick-folder" title="Choose folder" onclick={pickFolder}>▸</button>
  </div>
  <Select
    testid="model-select"
    groups={pickerGroups(app.models)}
    ontogglegroup={toggleProviderGroup}
    bind:value={app.selectedModel}
    placeholder="model…"
  />
  <ProfileRow
    folder={app.folder} modelID={app.selectedModel}
    bind:profile={app.selectedProfile} bind:remember={app.rememberProfile}
    onpickaws={pickAWS} onlaunchanyway={go}
  />
  {#if rcWanted && selectedRouted}
    <p class="dim" data-testid="rc-hint">Remote control skipped — native Anthropic sessions only</p>
  {/if}
  <button class="launch" data-testid="launch-button" disabled={busy || !!app.launching} onclick={go}>
    {busy || app.launching ? "LAUNCHING…" : "LAUNCH"}
  </button>
  {#if app.launchError}
    <p class="err" data-testid="launch-error">{app.launchError}</p>
  {/if}
</div>

<style>
  .panel { display: flex; flex-direction: column; gap: var(--sp-2); position: relative; }
  .folder { display: flex; gap: var(--sp-1); }
  input {
    background: var(--surface-2); color: var(--text-0);
    border: 1px solid var(--border-0); border-radius: var(--r-2);
    padding: 6px 8px; font-size: var(--fs-1); min-width: 0;
    flex: 1; font-family: var(--font-mono);
  }
  input:focus { outline: none; border-color: var(--accent-dim); }
  .ghost {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 0 9px; cursor: pointer;
  }
  .ghost:hover { color: var(--text-0); background: var(--surface-3); }
  .launch {
    background: var(--accent); color: var(--on-accent); border: 0;
    border-radius: var(--r-2); padding: 8px; cursor: pointer;
    font-weight: 600; letter-spacing: 0.08em; font-size: var(--fs-1);
    transition: background var(--t-fast) var(--ease-out), transform var(--t-fast) var(--ease-out);
  }
  .launch:hover:not(:disabled) { background: var(--accent-hover); }
  .launch:active:not(:disabled) { transform: scale(0.98); }
  .launch:disabled { background: var(--accent-dim); cursor: default; }
  .err { color: var(--crit); font-size: var(--fs-1); margin: 0; }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
</style>
