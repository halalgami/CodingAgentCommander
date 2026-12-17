<script>
  // Installs Commander's pinned, checksum-checked Ollama (Phase D): what,
  // why, size, where, then progress with a log and Cancel.
  import { app } from "../stores.svelte.js";
  import { LocalOllamaState, InstallLocalOllama, CancelLocalOllamaInstall } from "../../../wailsjs/go/main/App.js";
  import { EventsOn } from "../../../wailsjs/runtime/runtime.js";
  import { fmtGB } from "../local-models.js";
  import { modalFocus } from "../modal-focus.js";
  import Busy from "./Busy.svelte";
  let startedAt = $state(0);

  let st = $state(null);
  let running = $state(false);
  let done = $state(false);
  let error = $state("");
  let lines = $state([]);
  let prog = $state(null);
  let logEl = $state(null);

  $effect(() => {
    if (!app.localInstallOpen) return;
    LocalOllamaState().then((s) => (st = s)).catch(() => {});
    const on = (name, cb) => { try { return EventsOn(name, cb); } catch { return null; } };
    const offs = [
      on("local-ollama-install:log", (l) => { lines = [...lines, l]; }),
      on("local-ollama-install:progress", (p) => { prog = p; }),
      on("local-ollama-install:done", () => { running = false; done = true; app.localInstallDone = (app.localInstallDone || 0) + 1; }),
      on("local-ollama-install:error", (e) => { running = false; error = "" + e; }),
    ];
    return () => offs.forEach((off) => off && off());
  });
  $effect(() => { lines; if (logEl) logEl.scrollTop = logEl.scrollHeight; });

  function install() {
    error = ""; done = false; lines = []; prog = null; running = true; startedAt = Date.now();
    InstallLocalOllama();
  }
  function close() {
    if (running) return;
    app.localInstallOpen = false;
    error = ""; done = false; lines = []; prog = null;
  }
</script>

{#if app.localInstallOpen}
  <div class="backdrop" onclick={close} aria-hidden="true"></div>
  <div class="modal" role="dialog" aria-modal="true" aria-label="Install Ollama" tabindex="-1" data-testid="local-install" use:modalFocus={{ onEscape: () => { if (!running) close(); } }}>
    <h2>Install Ollama on this Mac</h2>
    <p>Ollama runs models on this Mac. Commander downloads version {st?.pinVersion}
      ({fmtGB(st?.pinSize)}) from Ollama's GitHub releases, checks it against a pinned sha256 checksum,
      and keeps it in your user folder (Application Support/Commander/runtime). It listens only on 127.0.0.1,
      starts when a local model needs it, and stops when you quit Commander.</p>
    <p class="dim">Models are stored where Ollama keeps them (~/.ollama/models).</p>
    {#if running}
      <div data-testid="local-install-progress">
        <Busy testid="local-runtime-busy" since={startedAt}
          label={!prog ? "Starting the download…" : prog.phase === "extract" ? "Unpacking…" : `Downloading: ${fmtGB(prog.Done)} of ${fmtGB(prog.Total)}`} />
        {#if prog?.phase === "download" && prog.Total}<progress max={prog.Total} value={prog.Done || 0}></progress>{:else}<progress></progress>{/if}
      </div>
    {/if}
    {#if lines.length}<pre class="log" data-testid="local-install-log" bind:this={logEl}>{lines.join("\n")}</pre>{/if}
    {#if error}<p class="err" data-testid="local-install-error">{error}</p>{/if}
    {#if done}<p class="ok" data-testid="local-install-done">Installed.</p>{/if}
    <div class="actions">
      {#if running}
        <button data-testid="local-install-cancel" onclick={CancelLocalOllamaInstall}>Cancel</button>
      {:else}
        <button class="ghost" data-testid="local-install-close" onclick={close}>{done ? "Close" : "Not now"}</button>
        {#if !done}<button class="go" data-testid="local-install-go" onclick={install}>{error ? "Retry" : `Install (${fmtGB(st?.pinSize)})`}</button>{/if}
      {/if}
    </div>
  </div>
{/if}

<style>
  progress { width: 100%; }
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 14%; left: 50%; transform: translateX(-50%);
    width: min(560px, 92vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
  }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; }
  p { margin: 0; font-size: var(--fs-1); }
  .dim { color: var(--text-2); }
  .err { color: var(--crit); }
  .ok { color: var(--ok); }
  .log { max-height: 180px; overflow: auto; background: var(--surface-0); padding: 8px; border-radius: var(--r-2); font-size: var(--fs-0); margin: 0; }
  .actions { display: flex; justify-content: flex-end; gap: var(--sp-2); margin-top: var(--sp-2); }
  button { background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1); }
  .ghost { background: none; }
  .go { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
</style>
