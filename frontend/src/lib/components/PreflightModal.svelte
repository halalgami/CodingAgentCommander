<script>
  import { app, preflightAnyway, preflightOpenProviders, preflightCancel } from "../stores.svelte.js";

  const pf = $derived(app.preflight);
  let cancelBtn = $state(null);

  // Focus Cancel, not "anyway": Enter on a failed check must not launch into
  // the failure it just reported.
  $effect(() => {
    if (pf) queueMicrotask(() => cancelBtn?.focus());
  });

  function onkeydown(e) {
    if (e.key === "Escape") { e.stopPropagation(); preflightCancel(); }
  }

  // Key, billing and model-access failures are all fixed in Providers; an
  // unreachable endpoint is a model setting, so Providers is no help there.
  const showProviders = $derived(pf && pf.kind !== "unreachable");
  const verb = $derived(pf?.action === "swap" ? "Swap" : "Launch");
</script>

{#if pf}
  <div class="backdrop" onclick={preflightCancel} aria-hidden="true"></div>
  <div class="modal" data-testid="preflight" role="alertdialog" aria-modal="true" tabindex="-1"
       aria-labelledby="preflight-title" aria-describedby={pf.detail ? "preflight-detail" : undefined} {onkeydown}>
    <h2>{verb} stopped</h2>
    <p class="title" id="preflight-title" data-testid="preflight-title">{pf.title}</p>
    {#if pf.detail}
      <p class="detail" id="preflight-detail" data-testid="preflight-detail">{pf.detail}</p>
    {/if}
    <div class="actions">
      <button class="ghost anyway" data-testid="preflight-anyway" onclick={preflightAnyway}>{verb} anyway</button>
      <span class="grow"></span>
      {#if showProviders}
        <button class="ghost" data-testid="preflight-providers" onclick={preflightOpenProviders}>Open Providers</button>
      {/if}
      <button class="go" data-testid="preflight-cancel" bind:this={cancelBtn} onclick={preflightCancel}>Cancel</button>
    </div>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-backdrop); }
  .modal {
    position: fixed; top: 22%; left: 50%; transform: translateX(-50%);
    width: min(520px, 90vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    border-top: 2px solid var(--crit);
    padding: var(--sp-4); box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; gap: var(--sp-2);
    animation: pop var(--t-med) var(--ease-out);
  }
  @keyframes pop { from { transform: translateX(-50%) translateY(-6px); opacity: 0; } }
  h2 { margin: 0; font-size: var(--fs-2); font-weight: 600; letter-spacing: 0.04em; }
  .title { margin: 0; font-size: var(--fs-1); color: var(--text-0); line-height: 1.45; }
  .detail {
    font-family: var(--font-mono); font-size: var(--fs-0); color: var(--text-2);
    margin: 0; word-break: break-word; max-height: 8em; overflow: auto;
    background: var(--surface-2); border: 1px solid var(--border-0); border-radius: var(--r-2);
    padding: 6px 8px;
  }
  .actions { display: flex; align-items: center; gap: var(--sp-2); margin-top: var(--sp-2); }
  .grow { flex: 1; }
  .ghost {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 14px; cursor: pointer; font-size: var(--fs-1);
  }
  .anyway { color: var(--text-2); }
  .go {
    background: var(--accent); color: var(--on-accent); border: 0;
    border-radius: var(--r-2); padding: 6px 18px; cursor: pointer;
    font-weight: 600; letter-spacing: 0.06em; font-size: var(--fs-1);
  }
  @media (prefers-reduced-motion: reduce) { .modal { animation: none; } }
</style>
