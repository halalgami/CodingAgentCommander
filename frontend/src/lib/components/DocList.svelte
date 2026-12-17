<script>
  // The list column: search, tabs, rows. Selection and query live in `lib`
  // (docview.svelte.js) so reopening the library for the same project
  // restores them; everything that decides grouping/pin order is in docs.js.
  import { lib, selectDoc } from "../docview.svelte.js";
  import { fuzzyFilter } from "../fuzzy.js";
  import { relDocTime, groupDocs, recentDocs } from "../docs.js";

  // pending: the listing for the current project has not arrived yet.
  let { listing, error = "", pending = false, now = 0, pins = [] } = $props();

  // Rows rendered at most; a cut is announced, and counts use the full set.
  const CAP = 200;

  let collapsed = $state({}); // type -> true when that All-tab group is folded

  const entries = $derived(listing.entries ?? []);
  // "This session" exists only when the library was opened for a session: a
  // project listing carries no sinceStart flags.
  const hasSession = $derived(!!lib.windowID);
  const tab = $derived(lib.tab === "session" && !hasSession ? "recent" : lib.tab);
  const since = $derived(entries.filter((e) => e.sinceStart));
  // A freshly launched session has nothing at or after its launch time, so
  // the since-set is EMPTY. Rather than a blank list, fall back to showing
  // everything -- with a visible note, because a filter that silently shows
  // nothing is the same lie as a silent truncation cap. A genuinely empty
  // project still gets the ordinary empty state.
  const fallbackToAll = $derived(tab === "session" && entries.length > 0 && since.length === 0);
  const scoped = $derived(tab === "session" && !fallbackToAll ? since : entries);
  const matched = $derived(fuzzyFilter(lib.query, scoped, (e) => e.rel));

  const fullSections = $derived.by(() => {
    if (tab === "all") return groupDocs(matched).map((g) => ({ ...g, group: true }));
    if (tab === "recent") {
      const r = recentDocs(matched, pins);
      const out = [];
      if (r.pinned.length) out.push({ type: "pinned", label: "📌 Pinned", entries: r.pinned });
      if (r.recent.length) out.push({ type: "recent", label: r.pinned.length ? "Recent" : "", entries: r.recent });
      return out;
    }
    return [{ type: "session", label: "", entries: matched }];
  });
  // The cap applies across sections in display order; a folded group spends
  // none of it. `count` is always the uncapped size.
  const sections = $derived.by(() => {
    let left = CAP;
    return fullSections.map((s) => {
      const rows = collapsed[s.type] ? [] : s.entries.slice(0, Math.max(0, left));
      left -= rows.length;
      return { ...s, count: s.entries.length, rows };
    });
  });
  const rendered = $derived(sections.reduce((n, s) => n + s.rows.length, 0));
  const capped = $derived(sections.some((s) => !collapsed[s.type] && s.rows.length < s.count));

  function base(rel) { return rel.split("/").pop(); }
  function dir(rel) { const p = rel.split("/"); p.pop(); return p.join("/") || "project root"; }
</script>

<div class="list" data-testid="docs-list">
  <input
    class="search" data-testid="docs-search" placeholder="Search documents…"
    bind:value={lib.query}
  />
  <div class="seg" role="tablist">
    {#if hasSession}
      <!-- For a session recovered from tmux after an app restart, "this
           session" is measured from when the app first saw it. -->
      <button
        role="tab" data-testid="docs-tab-session" aria-selected={tab === "session"}
        class:on={tab === "session"} onclick={() => (lib.tab = "session")}
        title="Changed since this session started. For a session recovered after an app restart, that means since the app restarted, not since Claude began."
      >This session<em>{since.length}</em></button>
    {/if}
    <button
      role="tab" data-testid="docs-tab-recent" aria-selected={tab === "recent"}
      class:on={tab === "recent"} onclick={() => (lib.tab = "recent")}
    >Recent</button>
    <button
      role="tab" data-testid="docs-tab-all" aria-selected={tab === "all"}
      class:on={tab === "all"} onclick={() => (lib.tab = "all")}
    >All<em>{entries.length}</em></button>
  </div>

  {#if fallbackToAll}
    <p class="note" data-testid="docs-filter-fallback">
      Nothing changed since this session started — showing all {entries.length}.
    </p>
  {/if}

  <div class="rows">
    {#if error}
      <p class="err" data-testid="docs-list-error">{error}</p>
    {:else if !pending && !matched.length}
      <p class="note" data-testid="docs-empty">
        {lib.query ? "No documents match." : "No documents in this project yet."}
      </p>
    {/if}

    {#each sections as s (s.type)}
      {#if s.group}
        <button
          class="grp" data-testid="docs-group-{s.type}" aria-expanded={!collapsed[s.type]}
          onclick={() => (collapsed[s.type] = !collapsed[s.type])}
        ><span>{collapsed[s.type] ? "▸" : "▾"} {s.label}</span><em>{s.count}</em></button>
      {:else if s.label}
        <div class="grp static"><span>{s.label}</span><em>{s.count}</em></div>
      {/if}
      {#if !collapsed[s.type]}
        {#each s.rows as e (e.rel)}
          <button
            class="row" class:on={e.rel === lib.sel} data-testid="docs-row-{e.rel}"
            aria-current={e.rel === lib.sel ? "true" : undefined}
            title={e.rel} onclick={() => selectDoc(e.rel)}
          >
            <span class="rmain">
              <span class="fn">{base(e.rel)}{#if e.sinceStart}<span class="pip" title="changed since this session started">•</span>{/if}</span>
              <span class="dir">{dir(e.rel)}</span>
            </span>
            <span class="rmeta">{relDocTime(e.modTime, now)}<br />{Math.max(1, Math.round(e.size / 1024))} KB</span>
          </button>
        {/each}
      {/if}
    {/each}

    {#if capped}
      <p class="note" data-testid="docs-list-capped">
        Showing {rendered} of {matched.length} — refine the search.
      </p>
    {/if}
    {#if listing.truncated}
      <p class="note" data-testid="docs-list-truncated">
        This project has more documents than the listing cap — narrow the project or open them externally.
      </p>
    {/if}
  </div>
</div>

<style>
  .list {
    width: 310px; flex-shrink: 0; display: flex; flex-direction: column; min-height: 0;
    border-right: 1px solid var(--border-0);
  }
  .search {
    margin: var(--sp-3) var(--sp-3) var(--sp-2); background: var(--surface-2); color: var(--text-0);
    border: 1px solid var(--border-0); border-radius: var(--r-2);
    padding: 7px 9px; font-size: var(--fs-1);
  }
  .search:focus { outline: none; border-color: var(--accent-dim); }
  .seg {
    display: flex; margin: 0 var(--sp-3) var(--sp-2); padding: 2px;
    background: var(--surface-2); border: 1px solid var(--border-0); border-radius: var(--r-2);
  }
  .seg button {
    flex: 1; background: none; border: 0; color: var(--text-1); padding: 4px 0;
    border-radius: var(--r-1); font-size: var(--fs-0); cursor: pointer;
  }
  .seg button.on { background: var(--surface-3); color: var(--text-0); }
  .seg em { font-style: normal; color: var(--text-2); margin-left: 3px; }
  .rows { flex: 1; overflow-y: auto; padding: 0 6px 10px; min-height: 0; }
  .grp {
    width: 100%; display: flex; align-items: center; gap: 6px; background: none; border: 0;
    color: var(--text-2); font-size: 10px; letter-spacing: 0.08em; text-transform: uppercase;
    padding: 10px 6px 4px; cursor: pointer; text-align: left;
  }
  .grp.static { cursor: default; }
  .grp em { font-style: normal; margin-left: auto; }
  .row {
    width: 100%; display: flex; gap: var(--sp-2); align-items: flex-start; text-align: left;
    background: none; border: 0; color: var(--text-0); cursor: pointer;
    padding: 6px 7px; border-radius: var(--r-1);
  }
  .row:hover { background: var(--surface-2); }
  .row.on { background: var(--accent-faint); }
  .rmain { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .fn {
    font-size: var(--fs-1); font-weight: 600;
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .dir {
    font-size: var(--fs-0); color: var(--text-2);
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .rmeta { font-size: var(--fs-0); color: var(--text-2); white-space: nowrap; text-align: right; }
  .pip { color: var(--accent); margin-left: var(--sp-1); }
  .note { color: var(--text-2); font-size: var(--fs-1); margin: var(--sp-1) var(--sp-3) var(--sp-2); }
  .rows .note { margin: var(--sp-2) 6px; }
  .err { color: var(--crit); font-size: var(--fs-1); margin: var(--sp-2) 6px; }
</style>
