<script>
  // One waiting line for the local-model stages: a spinner, what it's waiting
  // on, and (with `since`) the seconds so far, so a slow step reads as busy,
  // not stuck. Reduced motion stops the spin; the seconds still count.
  let { label = "", since = 0, testid = "busy", inline = false } = $props();
  let now = $state(Date.now());
  // Keyed on since: a wait that starts after mount still counts.
  $effect(() => {
    if (!since) return;
    now = Date.now();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  const secs = $derived(since ? Math.max(0, Math.floor((now - since) / 1000)) : 0);
</script>

<span class="busy" class:inline data-testid={testid} role="status" aria-live="polite">
  <span class="spin" aria-hidden="true"></span>
  <span class="lbl">{label}</span>{#if since && secs > 0}<span class="secs" aria-hidden="true" data-testid="{testid}-secs">{secs} s</span>{/if}
</span>

<style>
  .busy { display: flex; align-items: center; gap: 6px; color: var(--text-1); font-size: var(--fs-1); margin: var(--sp-1) 0; }
  .busy.inline { display: inline-flex; margin: 0; font-size: var(--fs-0); }
  .lbl { min-width: 0; }
  .secs { color: var(--text-2); font-variant-numeric: tabular-nums; }
  .secs::before { content: "· "; }
  .spin {
    width: 10px; height: 10px; flex: 0 0 auto; border-radius: 50%;
    border: 2px solid var(--border-0); border-top-color: var(--accent);
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
</style>
