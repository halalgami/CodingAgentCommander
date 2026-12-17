<script>
  // The one Documents panel: list + reader (+ Task 7's helper column), as a
  // wide drawer or popped out over the whole area below the titlebar.
  import DocList from "./DocList.svelte";
  import DocReader from "./DocReader.svelte";
  import DocHelper from "./DocHelper.svelte";
  import DocRail from "./DocRail.svelte";
  import { lib, closeLibrary, toggleLayout, helperOpen, toggleHelper } from "../docview.svelte.js";
  import { listProjectDocs, listSessionDocs } from "../projectdocs.js";
  import { togglePin, sessionTabLists } from "../docs.js";
  import { prefs, setPref } from "../prefs.svelte.js";
  import { side } from "../sidebar.svelte.js";

  const EMPTY = { entries: [], truncated: false, root: "" };
  // `key` records which request (root + windowID) a listing answers, so a
  // response for a project the library has since left is never trusted.
  let listing = $state({ ...EMPTY, key: "" });
  let error = $state("");
  let loading = $state(false);
  let now = $state(0);
  let refreshKey = $state(0);
  let panel = $state(null);
  let seq = 0; // stale-response guard: only the newest request may land

  const reqKey = $derived(lib.root + "::" + lib.windowID);

  // The helper column's shown/hidden state is the docHelperOpen pref.
  const showHelper = $derived(helperOpen());

  async function load() {
    const windowID = lib.windowID, root = lib.root, key = root + "::" + windowID;
    const mine = ++seq;
    loading = true;
    try {
      // A session listing carries the sinceStart flags; a project listing
      // cannot, so "This session" is only offered when there is a session.
      const l = windowID ? await listSessionDocs(windowID) : await listProjectDocs(root);
      if (mine !== seq) return;
      listing = { ...l, key };
      now = Math.floor(Date.now() / 1000);
      error = "";
    } catch (e) {
      if (mine !== seq) return;
      listing = { ...EMPTY, key };
      error = "" + e;
    }
    loading = false;
  }

  $effect(() => {
    lib.root; lib.windowID;
    load();
  });

  // Refresh is the whole staleness story: no watcher, because watching a
  // repository is a resource question a button answers for free.
  function refresh() { load(); refreshKey++; }

  // The root Go itself validated wins over whatever (possibly stale or empty)
  // root the caller had on hand -- a session card whose stats have not polled
  // a cwd yet passes "", but the LIST still works because Go resolves the
  // session's cwd from the registry. Using Go's answer for display, pins and
  // every render keeps the frontend and the read guard agreeing on the folder.
  // Until the listing for the CURRENT request arrives, there is no trusted
  // root: the list shows nothing and the reader renders nothing, rather than
  // the new project's rel against the old project's folder.
  const fresh = $derived(listing.key === reqKey);
  const current = $derived(fresh ? listing : EMPTY);
  const root = $derived(fresh ? listing.root || lib.root : "");
  const projectName = $derived(root.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || root);
  const entry = $derived((current.entries ?? []).find((e) => e.rel === lib.sel) ?? null);
  const pins = $derived.by(() => {
    const p = prefs.docPins?.[root];
    return Array.isArray(p) ? p : [];
  });

  // openDoc on "This session": a doc the session tab does not list would be
  // selected but invisible, so move to Recent. Only after openDoc (lib.reveal)
  // -- picking the session tab by hand is never undone.
  $effect(() => {
    if (!lib.reveal || !fresh) return;
    lib.reveal = false;
    if (lib.tab === "session" && lib.windowID && lib.sel && !sessionTabLists(current.entries, lib.sel)) {
      lib.tab = "recent";
    }
  });

  function onpin() {
    if (!root || !lib.sel) return;
    // Prefs come from localStorage: a hand-edited or corrupt entry must not
    // reach togglePin as a string (it would spread into characters).
    const all = $state.snapshot(prefs.docPins);
    const byRoot = all && typeof all === "object" && !Array.isArray(all) ? all : {};
    const safe = { ...byRoot, [root]: Array.isArray(byRoot[root]) ? byRoot[root] : [] };
    setPref("docPins", togglePin(safe, root, lib.sel));
  }

  // Esc steps back one level: contents -> list (reading mode) -> main view ->
  // drawer -> closed.
  function back() {
    if (lib.contentsOpen) lib.contentsOpen = false;
    else if (lib.listOpen && lib.sel) lib.listOpen = false;
    else if (lib.layout === "main") lib.layout = "drawer";
    else closeLibrary();
  }

  // Focus and Escape follow Drawer.svelte: Esc is scoped to the panel, never
  // window, so the terminal keeps its interrupt key when nothing is open.
  $effect(() => {
    if (!panel) return;
    const prev = document.activeElement;
    (panel.querySelector('[data-testid="docs-search"]') ?? panel).focus();
    return () => prev?.focus?.();
  });

  // The pop-out's Tab stops, in DOM order. The document frame is one stop: it
  // is sandbox="" (no script), so keys pressed inside it never reach this
  // panel -- Tab out of it lands on a sentinel below, which continues the cycle.
  const STOPS = 'input, button, select, textarea, iframe, a[href], [tabindex]:not([tabindex="-1"])';
  function stops() {
    return [...panel.querySelectorAll(STOPS)]
      .filter((n) => !n.disabled && !n.hasAttribute("data-sentinel") && n.getClientRects().length);
  }
  function wrapTo(end) {
    const els = stops();
    (els.length ? (end === "first" ? els[0] : els[els.length - 1]) : panel).focus();
  }

  function onkeydown(e) {
    if (e.key === "Escape") { e.stopPropagation(); back(); return; }
    // Only the pop-out traps Tab: beside the drawer the sidebar stays live.
    if (e.key !== "Tab" || lib.layout !== "main") return;
    const els = stops();
    if (!els.length) return;
    const first = els[0], last = els[els.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }

  // A reactive update can destroy the focused element and park focus on
  // <body>, which the panel's own handler never sees. Listen at the window,
  // but act only when focus sits on <body> (see Drawer.svelte for why focus
  // is never pulled back instead) -- or, beside the drawer, on a control in the
  // session sidebar, unless that control or an open sidebar menu owns Esc.
  function sidebarOwnsNothing(a) {
    if (lib.layout !== "drawer" || !a?.closest?.('[data-testid="sidebar"]')) return false;
    if (a.matches('input, textarea, select, [contenteditable="true"]')) return false;
    return !document.querySelector('[data-testid="sidebar"] [role="menu"]');
  }
  $effect(() => {
    function onWindowKey(e) {
      if (e.key !== "Escape") return;
      // A sidebar card drag owns Esc while it is live: it cancels the drag only.
      if (side.dragging) return;
      const a = document.activeElement;
      if (a && a !== document.body && !sidebarOwnsNothing(a)) return;
      e.preventDefault();
      back();
    }
    window.addEventListener("keydown", onWindowKey, true);
    return () => window.removeEventListener("keydown", onWindowKey, true);
  });
</script>

{#if lib.layout === "drawer"}
  <!-- Over the terminal only: the session sidebar stays undimmed and clickable,
       so another card's 📄 switches the library instead of closing it. -->
  <div class="backdrop" data-testid="docs-backdrop" onclick={closeLibrary} aria-hidden="true"></div>
{/if}
<div
  class="panel {lib.layout}" data-testid="docs-library" data-layout={lib.layout}
  bind:this={panel} {onkeydown} role="dialog" aria-modal={lib.layout === "main"} aria-label="Documents" tabindex="-1"
>
  {#if lib.layout === "main"}
    <!-- Focus sentinels: reached only when focus leaves the document frame
         (whose keys the panel never sees), they continue the Tab cycle. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (focus-trap sentinel: hidden, and hands focus straight on) -->
    <span class="sentinel" tabindex="0" data-sentinel aria-hidden="true" onfocus={() => wrapTo("last")}></span>
  {/if}
  <header>
    <span class="ttl">DOCUMENTS</span>
    <span class="proj" data-testid="docs-project" title={root}>{projectName}</span>
    <span class="sp"></span>
    <button
      class="hbtn" class:on={showHelper} data-testid="helper-toggle" aria-pressed={showHelper ? "true" : "false"}
      title={showHelper ? "Hide the helper (⌘⇧H)" : "Show the helper (⌘⇧H)"} onclick={toggleHelper}
    >◨ Helper</button>
    <button class="hbtn" data-testid="docs-refresh" title="Refresh" onclick={refresh} disabled={loading}>⟳</button>
    <button
      class="hbtn" data-testid="docs-popout" onclick={toggleLayout}
      title={lib.layout === "main" ? "Back to the drawer" : "Pop out to the main view"}
    >⤢</button>
    <button
      class="hbtn" data-testid="docs-close" title="Close (Esc, ⌘⇧O)" aria-label="Close"
      aria-keyshortcuts="Escape Meta+Shift+O" onclick={closeLibrary}
    >✕</button>
  </header>
  <div class="cols">
    {#if lib.listOpen || !lib.sel}
      <DocList listing={current} error={fresh ? error : ""} pending={!fresh} {now} {pins} />
    {:else}
      <DocRail />
    {/if}
    <DocReader
      {root} rel={lib.sel} {entry} {now} {refreshKey}
      pinned={pins.includes(lib.sel)} {onpin}
    />
    {#if showHelper}
      <!-- Same trusted root as the reader: "" until the current listing lands. -->
      <aside class="helper-slot" data-testid="docs-helper-slot">
        <DocHelper {root} rel={root ? lib.sel : ""} {refreshKey} />
      </aside>
    {/if}
  </div>
  {#if lib.layout === "main"}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (focus-trap sentinel: hidden, and hands focus straight on) -->
    <span class="sentinel" tabindex="0" data-sentinel aria-hidden="true" onfocus={() => wrapTo("first")}></span>
  {/if}
</div>

<style>
  /* Starts after the sidebar and its resize divider (App.svelte sizes them by
     --sidebar-w and --sidebar-divider-w), so the session list is neither
     dimmed nor click-blocked and the divider still drags. */
  .backdrop {
    position: fixed; inset: var(--titlebar-h) 0 0 calc(var(--sidebar-w) + var(--sidebar-divider-w)); background: oklch(0% 0 0 / 0.45);
    z-index: var(--layer-backdrop);
  }
  .panel {
    position: fixed; top: var(--titlebar-h); right: 0; bottom: 0;
    background: var(--surface-1); z-index: var(--layer-drawer);
    display: flex; flex-direction: column; outline: none;
  }
  /* Drawer: over the terminal, the session sidebar still in view. */
  .panel.drawer {
    width: min(1000px, 78vw, calc(100vw - var(--sidebar-w) - var(--sidebar-divider-w))); border-left: 1px solid var(--border-0);
    box-shadow: -20px 0 40px oklch(0% 0 0 / 0.45);
    animation: slide var(--t-med) var(--ease-out);
  }
  /* Main: the whole area below the titlebar, session sidebar included. */
  .panel.main { left: 0; }
  @keyframes slide { from { transform: translateX(24px); opacity: 0; } }
  header {
    display: flex; align-items: center; gap: 10px; flex: 0 0 auto;
    padding: 10px 14px; border-bottom: 1px solid var(--border-0);
  }
  .ttl { font-size: var(--fs-0); letter-spacing: 0.08em; color: var(--text-1); }
  .proj { font-weight: 600; font-size: var(--fs-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sp { flex: 1; }
  .hbtn {
    white-space: nowrap; background: none; border: 1px solid transparent; color: var(--text-1);
    border-radius: var(--r-1); padding: 3px 7px; cursor: pointer; font-size: var(--fs-1);
  }
  .hbtn:hover:not(:disabled) { border-color: var(--border-0); color: var(--text-0); }
  .hbtn.on { border-color: var(--accent-dim); color: var(--accent); }
  .cols { flex: 1; display: flex; min-height: 0; }
  .sentinel { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .helper-slot { width: 280px; flex-shrink: 0; border-left: 1px solid var(--border-0); overflow-y: auto; }
</style>
