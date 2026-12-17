<script>
  // Providers → Ollama · this Mac: what's running, network exposure, and the
  // one action that gets it working (Start or Install). Loopback only.
  import { onMount } from "svelte";
  import { app, reloadModels } from "../stores.svelte.js";
  import { LocalOllamaState, RefreshLocalOllamaState, StartLocalOllama } from "../../../wailsjs/go/main/App.js";
  import { localStatus, exposedText, fmtGB } from "../local-models.js";
  import Busy from "./Busy.svelte";

  let st = $state(null);
  let busy = $state(false);
  let error = $state("");

  let checking = $state(false);
  async function load(fresh) {
    if (fresh) checking = true;
    try { st = fresh ? await RefreshLocalOllamaState() : await LocalOllamaState(); } catch (e) { error = "" + e; }
    checking = false;
  }
  $effect(() => { load(false); });
  // The install modal reports done by bumping this.
  let seenInstall = app.localInstallDone || 0;
  $effect(() => { const n = app.localInstallDone || 0; if (n !== seenInstall) { seenInstall = n; load(true); } });

  // The models on this Mac, listed where they're added; Manage (Test,
  // Remove, updates) is Capabilities → Models on this Mac.
  const models = $derived((app.catalog || []).filter((m) => m.provider === "ollama-local"));
  const roleName = { session: "Sessions", helper: "Image helper" };
  function roleText(m) {
    if (m.missing) return "Not on this Mac any more";
    if (!m.localChecked) return "Not checked yet";
    return m.localRoles?.length ? m.localRoles.map((r) => roleName[r] || r).join(", ") : "No role";
  }
  // Load once when shown (not an effect on app.catalog: see LocalModelsManage).
  onMount(() => { reloadModels(); });
  // A model added or removed in the modal: show it here too.
  let wasOpen = false;
  $effect(() => {
    const open = app.localAddOpen;
    if (wasOpen && !open) reloadModels();
    wasOpen = open;
  });
  function manage() { app.drawer = "capabilities"; app.focusLocalModels++; }

  const status = $derived(localStatus(st));
  const exposed = $derived(exposedText(st?.exposed));

  let startedAt = $state(0);
  async function start() {
    busy = true; error = ""; startedAt = Date.now();
    try { await StartLocalOllama(false); await load(true); } catch (e) { error = "" + e; }
    busy = false;
  }
</script>

{#if st}
  <p class="status" class:ok={status.ok} data-testid="local-status">{status.text}</p>
  {#if exposed}<p class="warn" data-testid="local-exposed">{exposed}</p>{/if}
  {#if st.nonLoopbackHost}
    <p class="warn" data-testid="local-nonloopback">Commander can't use it until it also listens on this Mac only: set OLLAMA_HOST=127.0.0.1 and restart Ollama.</p>
  {/if}
  {#if st.found && st.updateAvailable}
    <button data-testid="local-update-btn" onclick={() => (app.localInstallOpen = true)}>Update runtime ({fmtGB(st.pinSize)})</button>
  {/if}
  <div class="acts">
    {#if status.action === "start" || status.action === "start-managed"}
      <button class="primary" data-testid="local-start-btn" disabled={busy} onclick={start}>Start Ollama</button>
    {:else if status.action === "install"}
      <button class="primary" data-testid="local-install-btn" onclick={() => (app.localInstallOpen = true)}>Install Ollama ({fmtGB(st.pinSize)})</button>
    {/if}
    {#if st.platform !== "intel"}<button data-testid="local-add-btn" onclick={() => { app.localAddOpen = true; app.localAddHidden = false; }}>Add a model…</button>{/if}
    <button class="ghost" data-testid="local-refresh" disabled={checking} onclick={() => load(true)}>Check again</button>
  </div>
  {#if busy}<Busy testid="local-start-busy" label="Starting Ollama…" since={startedAt} />
  {:else if checking}<Busy testid="local-refresh-busy" label="Checking Ollama on this Mac…" />{/if}
  {#if error}<p class="err">{error}</p>{/if}
  {#if app.localAddOpen && app.localAddHidden}
    <p class="model" data-testid="local-add-hidden">{app.localAddStatus || "Adding a model…"}
      <button class="link" data-testid="local-add-show" onclick={() => (app.localAddHidden = false)}>Show</button></p>
  {/if}
  <div class="models" data-testid="local-provider-models">
    {#each models as m (m.id)}
      <p class="model"><span class="nm">{m.label}</span>
        {#if m.localSize}<span class="dim">{fmtGB(m.localSize)}</span>{/if}
        <span class="dim">· {roleText(m)}</span></p>
    {:else}
      <p class="dim">No models on this Mac yet.</p>
    {/each}
    <button class="ghost" data-testid="local-manage-btn" onclick={manage}>Test, remove or update…</button>
  </div>
{/if}

<style>
  .link { background: none; border: 0; padding: 0 0 0 6px; color: var(--accent); text-decoration: underline; cursor: pointer; }
  .models { margin: var(--sp-1) 0 var(--sp-2); }
  .model { margin: 0 0 2px; font-size: var(--fs-1); display: flex; gap: 6px; }
  .dim { color: var(--text-2); font-size: var(--fs-0); }
  .status { margin: 0 0 var(--sp-2); color: var(--text-1); font-size: var(--fs-1); }
  .status.ok { color: var(--ok); }
  .warn { margin: 0 0 var(--sp-2); color: var(--warn); font-size: var(--fs-0); }
  .acts { display: flex; gap: var(--sp-1); margin-bottom: var(--sp-2); }
  .err { color: var(--crit); font-size: var(--fs-1); margin: var(--sp-1) 0 0; }
  button {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1);
  }
  .primary { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
  .ghost { background: none; }
</style>
