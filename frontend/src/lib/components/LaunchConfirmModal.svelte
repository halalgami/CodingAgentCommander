<script>
  import { app, confirmLaunch, cancelLaunch, openChatLog } from "../stores.svelte.js";
  import { relDocTime } from "../docs.js";
  import Select from "./Select.svelte";
  import ProfileRow from "./ProfileRow.svelte";
  import { pickerGroups, toggleProviderGroup } from "../modelGroupState.svelte.js";

  const lc = $derived(app.launchConfirm);

  let model = $state("");
  let mode = $state("new"); // "new" | "resume"
  let launchBtn = $state(null);
  let profile = $state("");
  let remember = $state(false);

  // undefined while LastChat is looked up, null when the folder has none.
  const last = $derived(lc?.last);
  const canResume = $derived(!!last && !last.running);
  const resumeID = $derived(mode === "resume" && canResume ? last.id : "");
  const lastName = $derived(last ? (last.title || last.firstPrompt || last.id) : "");
  const lastWhen = $derived(last?.updated ? relDocTime(Date.parse(last.updated) / 1000, Date.now() / 1000) : "");

  function go() {
    if (!lc.missing && model) confirmLaunch(lc.folder, model, resumeID, { profile, remember });
  }

  // When the modal opens, default the model to the entry's last-used one if it's
  // still in the catalog, else the current selection / first model; focus Launch.
  // Closing the chat log destroys the focused element; give focus back to the
  // box so its Escape and Enter keep working (else the drawer gets Escape).
  let hadLog = false;
  $effect(() => {
    const open = !!app.chatLog;
    if (hadLog && !open && lc) queueMicrotask(() => launchBtn?.focus());
    hadLog = open;
  });

  $effect(() => {
    if (lc) {
      const has = app.models.some((m) => m.id === lc.modelID);
      model = has ? lc.modelID : (app.selectedModel || app.models[0]?.id || "");
      mode = "new"; // today's behaviour stays the default
      profile = ""; remember = false;
      queueMicrotask(() => launchBtn?.focus());
    }
  });

  function onkeydown(e) {
    // Let the model dropdown own its own Enter/Esc — choosing or opening a model
    // must not bubble up and trigger Launch/Cancel (that reintroduces exactly the
    // accidental-launch this modal exists to prevent).
    if (e.target.closest?.(".sel")) return;
    if (app.chatLog) return; // the chat log over the box owns the keys
    if (e.key === "Escape") { e.stopPropagation(); cancelLaunch(); }
    else if (e.key === "Enter") {
      // Enter on another button is that button's click (a mode, View chat,
      // Cancel); swallowing it launched a fresh chat instead.
      const b = e.target.closest?.("button");
      if (b && b !== launchBtn) return;
      e.preventDefault(); go();
    }
  }
</script>

{#if lc}
  <div class="backdrop" onclick={cancelLaunch} aria-hidden="true"></div>
  <div class="modal" data-testid="launch-confirm" role="dialog" aria-modal="true" tabindex="-1"
       aria-label="Confirm launch" {onkeydown}>
    <h2>Launch session</h2>
    <p class="path" data-testid="launch-confirm-path">{lc.folder}</p>
    {#if lc.missing}
      <p class="warn" data-testid="launch-confirm-missing">This folder no longer exists on disk.</p>
    {/if}
    <span class="lbl">Model</span>
    <Select
      testid="launch-confirm-model"
      groups={pickerGroups(app.models)}
      ontogglegroup={toggleProviderGroup}
      bind:value={model}
      placeholder="model…"
    />
    <span class="lbl">Start</span>
    <div class="modes" role="radiogroup" aria-label="How to start">
      <button class="mode" role="radio" data-testid="launch-mode-new"
              aria-checked={mode === "new"} onclick={() => (mode = "new")}>
        <span class="mt">Start new chat</span>
        <span class="ms">A fresh conversation</span>
      </button>
      <button class="mode" role="radio" data-testid="launch-mode-resume"
              aria-checked={mode === "resume"} disabled={!canResume}
              onclick={() => (mode = "resume")}>
        <span class="mt">Resume last chat</span>
        {#if last === undefined}
          <span class="ms">Looking for the last chat…</span>
        {:else if last?.running}
          <span class="ms" dir="auto" title={lastName}>{lastName}</span>
          <span class="ms">Still running in a window — switch to it</span>
        {:else if last}
          <span class="ms" dir="auto" title={lastName}>{lastName}</span>
          <span class="ms">{lastWhen}{lastWhen ? " · " : ""}{last.messages} message{last.messages === 1 ? "" : "s"}</span>
        {:else}
          <span class="ms">No earlier chat in this folder</span>
        {/if}
      </button>
    </div>
    {#if last}
      <button class="link" data-testid="launch-view-log"
              onclick={() => openChatLog(lc.folder, last, model, lc.missing)}>View last chat…</button>
    {/if}
    <ProfileRow folder={lc.folder} modelID={model} resume={!!resumeID} prefix="launch-confirm-"
                bind:profile bind:remember />
    <div class="actions">
      <button class="ghost" data-testid="launch-confirm-cancel" onclick={cancelLaunch}>Cancel</button>
      <button class="go" data-testid="launch-confirm-go" bind:this={launchBtn}
              disabled={lc.missing || !model}
              onclick={go}>{resumeID ? "Resume" : "Launch"}</button>
    </div>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 22%; left: 50%; transform: translateX(-50%);
    width: min(520px, 90vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
    animation: pop var(--t-med) var(--ease-out);
  }
  @keyframes pop { from { transform: translateX(-50%) translateY(-6px); opacity: 0; } }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; letter-spacing: 0.04em; }
  .path {
    font-family: var(--font-mono); font-size: var(--fs-1); color: var(--text-1);
    margin: 0; word-break: break-all;
    background: var(--surface-2); border: 1px solid var(--border-0); border-radius: var(--r-2);
    padding: 6px 8px;
  }
  .warn { color: var(--crit); font-size: var(--fs-1); margin: 0; }
  .lbl { font-size: var(--fs-0); color: var(--text-2); text-transform: uppercase; letter-spacing: 0.08em; }
  .modes { display: grid; grid-template-columns: 1fr 1fr; gap: var(--sp-2); }
  .mode {
    display: flex; flex-direction: column; gap: 2px; align-items: flex-start; min-width: 0;
    text-align: start; background: var(--surface-2); color: var(--text-1);
    border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 8px 10px;
    cursor: pointer; font: inherit;
  }
  .mode:hover:not(:disabled) { background: var(--surface-3); }
  .mode[aria-checked="true"] { border-color: var(--accent); color: var(--text-0); }
  .mode:disabled { opacity: 0.55; cursor: default; }
  .mt { font-size: var(--fs-1); font-weight: 600; }
  .ms {
    font-size: var(--fs-0); color: var(--text-2); max-width: 100%;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .link {
    align-self: flex-start; background: none; border: 0; padding: 0; cursor: pointer;
    color: var(--text-2); font-size: var(--fs-0); text-decoration: underline;
  }
  .link:hover { color: var(--text-0); }
  .actions { display: flex; justify-content: flex-end; gap: var(--sp-2); margin-top: var(--sp-2); }
  .ghost {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 14px; cursor: pointer; font-size: var(--fs-1);
  }
  .ghost:hover { color: var(--text-0); background: var(--surface-3); }
  .go {
    background: var(--accent); color: var(--on-accent); border: 0;
    border-radius: var(--r-2); padding: 6px 18px; cursor: pointer;
    font-weight: 600; letter-spacing: 0.06em; font-size: var(--fs-1);
  }
  .go:hover:not(:disabled) { background: var(--accent-hover); }
  .go:disabled { background: var(--accent-dim); cursor: default; }
</style>
