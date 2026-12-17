<script>
  // Phase D: the first time a local model needs the user's own Ollama, ask.
  // "Don't ask again" is saved (Settings → Sessions can turn asking back on).
  // Start re-runs exactly what was asked for.
  import { app, toast } from "../stores.svelte.js";
  import { StartLocalOllama } from "../../../wailsjs/go/main/App.js";
  import { modalFocus } from "../modal-focus.js";
  import Busy from "./Busy.svelte";
  let startedAt = $state(0);

  const ls = $derived(app.localStart);
  let remember = $state(false);
  let busy = $state(false);
  let error = $state("");

  async function start() {
    const req = ls;
    busy = true; error = ""; startedAt = Date.now();
    try {
      await StartLocalOllama(remember);
      app.localStart = null;
      remember = false;
      await req.retry();
    } catch (e) {
      error = "" + e;
    } finally {
      busy = false;
    }
  }
  function cancel() { if (!busy) { app.localStart = null; remember = false; error = ""; } }
</script>

{#if ls}
  <div class="backdrop" onclick={cancel} aria-hidden="true"></div>
  <div class="modal" role="alertdialog" aria-modal="true" aria-label="Start Ollama" tabindex="-1" data-testid="local-start" use:modalFocus={{ onEscape: cancel }}>
    <h2>Ollama isn't running</h2>
    <p>This model runs on this Mac through {ls.kind === "app" ? "the Ollama app" : "Ollama (ollama serve)"}. Start it now?</p>
    <p class="dim">It listens only on this Mac (127.0.0.1).{#if ls.kind === "cli"} Commander stops it when you quit.{/if}</p>
    <label class="check">
      <input type="checkbox" data-testid="local-start-remember" bind:checked={remember} disabled={busy} />
      Don't ask again
    </label>
    {#if busy}<Busy testid="local-start-modal-busy" label="Starting Ollama…" since={startedAt} />{/if}
    {#if error}<p class="err" data-testid="local-start-error">{error}</p>{/if}
    <div class="actions">
      <button class="ghost" data-testid="local-start-cancel" onclick={cancel} disabled={busy}>Cancel</button>
      <button class="go" data-autofocus data-testid="local-start-go" onclick={start} disabled={busy}>Start Ollama</button>
    </div>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 22%; left: 50%; transform: translateX(-50%);
    width: min(460px, 90vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
  }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; }
  p { margin: 0; font-size: var(--fs-1); }
  .dim { color: var(--text-2); }
  .err { color: var(--crit); }
  .check { display: flex; gap: 6px; align-items: center; font-size: var(--fs-1); }
  .actions { display: flex; justify-content: flex-end; gap: var(--sp-2); margin-top: var(--sp-2); }
  button { background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1); }
  .ghost { background: none; }
  .go { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
</style>
