<script>
  import { app, launch, removeModel, reloadModels, toast } from "../stores.svelte.js";

  const w = $derived(app.retiredWarn);

  async function removeIt() {
    const id = w.modelID;
    app.retiredWarn = null;
    try {
      await removeModel(id);
      // The removed model can't stay selected: reloadModels picks the
      // default (or first) model when the selection has gone away.
      await reloadModels();
    } catch (e) { toast("" + e, "error"); }
  }
  async function launchAnyway() {
    const { resumeID: r, profile, remember } = w;
    app.retiredWarn = null;
    await launch(r, { force: true, profile, remember });
  }
  function cancel() { app.retiredWarn = null; }
  function onkeydown(e) { if (e.key === "Escape") { e.stopPropagation(); cancel(); } }
</script>

{#if w}
  <div class="backdrop" onclick={cancel} aria-hidden="true"></div>
  <div class="modal" role="alertdialog" aria-modal="true" aria-label="Model may be retired" tabindex="-1"
       data-testid="retired-warn" {onkeydown}>
    <h2>Model may be retired</h2>
    <p class="warn">{w.warning}</p>
    <div class="actions">
      <button class="ghost" data-testid="retired-cancel" onclick={cancel}>Cancel</button>
      <button data-testid="retired-remove" onclick={removeIt}>Remove from Models</button>
      <button class="go" data-testid="retired-launch" onclick={launchAnyway}>Launch anyway</button>
    </div>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 22%; left: 50%; transform: translateX(-50%);
    width: min(480px, 90vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
  }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; letter-spacing: 0.04em; }
  .warn { color: var(--warn); font-size: var(--fs-1); margin: 0; }
  .actions { display: flex; justify-content: flex-end; gap: var(--sp-2); margin-top: var(--sp-2); }
  button {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1);
  }
  button:hover { background: var(--surface-3); }
  .ghost { background: none; }
  .go { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
</style>
