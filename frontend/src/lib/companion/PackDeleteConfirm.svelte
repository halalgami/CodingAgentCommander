<script>
  // The pack delete confirmation, mounted once at the app root so both the
  // generator's library and Settings → Companion can ask for it (owner,
  // 2026-11-23). Modal on purpose: deleting saved art is irreversible.
  import { gen, cancelDeletePack, confirmDeletePack } from "./packgen.svelte.js";
</script>

{#if gen.confirmDelete}
  <div class="confirm-backdrop" data-testid="packgen-delete-backdrop"
    onclick={cancelDeletePack} aria-hidden="true"></div>
  <div class="confirm" role="alertdialog" aria-modal="true"
    aria-label="Delete this pack" data-testid="packgen-delete-confirm"
    onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); cancelDeletePack(); } }}
    tabindex="-1"
    {@attach (el) => { el.focus(); }}>
    <h3>Delete “{gen.confirmDelete.name}”?</h3>
    <p>
      This permanently removes {gen.confirmDelete.scenes}
      image{gen.confirmDelete.scenes === 1 ? "" : "s"} and cannot be undone.
      {#if gen.confirmDelete.loops > 0}
        It has {gen.confirmDelete.loops} motion
        loop{gen.confirmDelete.loops === 1 ? "" : "s"} and their source clips, which will also be deleted.
      {/if}
      {#if gen.confirmDelete.active}
        It is the pack currently in use, so the companion will have none until
        you pick another.
      {/if}
    </p>
    <p class="dim mono">{gen.confirmDelete.path}</p>
    <p class="dim">Export it first if you want a copy you can restore.</p>
    <div class="actions">
      <button class="ghost" data-testid="packgen-delete-cancel"
        onclick={cancelDeletePack}>Keep it</button>
      <button class="danger" data-testid="packgen-delete-go"
        disabled={gen.busy} onclick={confirmDeletePack}>
        {gen.busy ? "Deleting…" : "Delete permanently"}
      </button>
    </div>
  </div>
{/if}

<style>
  /* Modal, unlike the generator panel: it is irreversible, so it must not be
     dismissible by clicking past it onto something else. */
  .confirm-backdrop {
    position: fixed; inset: 0; background: oklch(0% 0 0 / 0.5);
    z-index: var(--layer-backdrop);
  }
  .confirm {
    position: fixed; top: 50%; left: 50%; transform: translate(-50%, -50%);
    z-index: var(--layer-modal, 90); width: min(420px, 92vw);
    background: var(--surface-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: var(--sp-4);
    display: flex; flex-direction: column; gap: var(--sp-2);
    box-shadow: 0 12px 40px oklch(0% 0 0 / 0.4); outline: none;
  }
  .confirm h3 { margin: 0; font-size: var(--fs-2); }
  .confirm p { margin: 0; font-size: var(--fs-1); }
  .dim { color: var(--text-2); }
  .mono { font-family: var(--font-mono); }
  .actions { display: flex; gap: var(--sp-2); align-items: center; padding-top: var(--sp-3); }
  button.danger {
    background: var(--danger, #e06c75); color: var(--surface-0); border: 0;
    border-radius: var(--r-1); padding: 7px 12px; cursor: pointer;
    font: inherit; font-size: var(--fs-1);
  }
  button.danger:disabled { opacity: 0.5; cursor: not-allowed; }
  button.ghost {
    background: none; border: 1px solid var(--border-0); color: var(--text-1);
    border-radius: var(--r-1); padding: 6px 10px; cursor: pointer; font: inherit;
    font-size: var(--fs-1);
  }
  button.ghost:hover { color: var(--text-0); background: var(--surface-2); }
</style>
