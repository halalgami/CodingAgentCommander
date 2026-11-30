<script>
  // One saved helper result, presentational only. Model output is untrusted:
  // every field renders as plain text (no {@html}), and a field of the wrong
  // shape renders as nothing rather than throwing.
  import { relDocTime } from "../docs.js";

  // rec: a saved record { action, modelId, modelLabel, created (unix ms), question?, result }.
  let { rec, now = 0, title = "" } = $props();

  const res = $derived(rec?.result && typeof rec.result === "object" ? rec.result : {});
  const str = (v) => (typeof v === "string" ? v : "");
  const list = (v) => (Array.isArray(v) ? v : []);
  const stamp = $derived.by(() => {
    const label = rec?.modelLabel || rec?.modelId || "";
    // Go stamps records with UnixMilli; relDocTime takes seconds.
    const when = rec?.created ? relDocTime(Math.floor(rec.created / 1000), now) : "";
    return [title, label, when].filter(Boolean).join(" · ");
  });
</script>

<div class="stamp">{stamp}</div>
{#if rec?.action === "summary"}
  <p class="gist">{str(res.gist)}</p>
  {#if list(res.points).length}
    <ul class="pts">
      {#each list(res.points) as p, i (i)}<li>{str(p)}</li>{/each}
    </ul>
  {/if}
{:else if rec?.action === "caveats"}
  {#if list(res.items).length}
    <ul class="cav">
      {#each list(res.items) as c, i (i)}
        <li>
          <span class="kind">{str(c?.kind).toUpperCase()}</span>
          <span class="ctext">{str(c?.text)}{#if str(c?.where)}<span class="where"> — {str(c.where)}</span>{/if}</span>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="none">Nothing notable.</p>
  {/if}
{:else if rec?.action === "ask"}
  <p class="q"><b>Q:</b> {str(rec.question)}</p>
  <p class="a"><b>A:</b> {str(res.answer)}</p>
  {#each list(res.quotes) as q, i (i)}<blockquote>{str(q)}</blockquote>{/each}
{/if}

<style>
  .stamp { color: var(--text-2); font-size: var(--fs-0); margin-bottom: 4px; }
  .gist, .q, .a, .none { margin: 0 0 6px; font-size: var(--fs-1); line-height: 1.45; overflow-wrap: anywhere; }
  .none { color: var(--text-2); }
  .pts { margin: 0 0 6px; padding-left: 16px; font-size: var(--fs-1); line-height: 1.45; }
  .pts li { overflow-wrap: anywhere; }
  .cav { list-style: none; margin: 0 0 6px; padding: 0; font-size: var(--fs-1); }
  .cav li { display: flex; gap: 8px; align-items: baseline; margin-bottom: 4px; }
  .kind {
    flex: 0 0 auto; min-width: 9ch; font-size: var(--fs-0); letter-spacing: 0.06em;
    color: var(--accent); font-family: var(--font-mono);
  }
  .ctext { overflow-wrap: anywhere; line-height: 1.4; }
  .where { color: var(--text-2); }
  blockquote {
    margin: 0 0 6px; padding-left: 8px; border-left: 2px solid var(--border-0);
    color: var(--text-1); font-size: var(--fs-0); overflow-wrap: anywhere;
  }
</style>
