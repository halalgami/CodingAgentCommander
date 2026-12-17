<script>
  // The reader column: bar + sandboxed frame. Go renders and sanitizes; this
  // component parses nothing (spec R2.2).
  import { openURL } from "../stores.svelte.js";
  import { lib, selectDoc } from "../docview.svelte.js";
  import { theme } from "../theme/theme.svelte.js";
  import { renderProjectDoc, openProjectDoc } from "../projectdocs.js";
  import { DOC_SANDBOX, docSrcdoc, docContentsSrcdoc, classifyDocLink, resolveDocRel, joinDocPath, relDocTime } from "../docs.js";

  // refreshKey: bumped by the header's Refresh to re-render the open doc.
  let { root, rel, entry = null, now = 0, refreshKey = 0, pinned = false, onpin } = $props();

  let render = $state(null); // { html, css } of the last good render
  let links = $state([]);
  let error = $state("");
  let linksOpen = $state(false);
  let copied = $state(false);
  let loading = $state(false);
  let shownKey = ""; // root::rel the current render/links belong to
  let seq = 0; // stale-response guard: a fast link hop must not be repainted by the older render

  async function load(r, rl) {
    const mine = ++seq;
    const key = r + "::" + rl;
    if (key !== shownKey) {
      // A different document: drop the old frame and links at once, so a
      // stale link can never be resolved against the new rel.
      render = null; links = []; error = ""; shownKey = key; lib.headings = [];
    }
    loading = true;
    try {
      const out = await renderProjectDoc(r, rl);
      if (mine !== seq) return;
      render = { html: out.html, css: out.css, contents: out.contentsHtml ?? "" };
      lib.headings = out.headings ?? [];
      // An inert link (javascript:, #anchor, unknown scheme) and a relative
      // one that climbs out of the project are not offered at all — the list
      // must not be a way to reach what the sanitizer or the guard refuses.
      links = (out.links ?? [])
        .map((l) => ({ ...l, kind: classifyDocLink(l.href) }))
        .filter((l) => l.kind === "external" || (l.kind === "doc" && resolveDocRel(rl, l.href)));
      error = "";
    } catch (e) {
      if (mine !== seq) return;
      // A refusal from the guard is the interesting failure, and readable:
      // binary, oversized and deleted files all land here, and all are what
      // "Open externally" exists for.
      render = null; links = []; error = "" + e;
    }
    loading = false;
  }

  $effect(() => {
    refreshKey;
    linksOpen = false;
    if (root && rel) load(root, rel);
    else { seq++; render = null; links = []; error = ""; shownKey = ""; loading = false; }
  });

  // The reader follows the app theme: resolved token values go into the
  // srcdoc stylesheet (docSrcdoc drops anything unsafe). Reading theme.h/c
  // re-themes the frame when the accent changes. The 72ch measure is the
  // spec's reading column; it is layout only, appended after Go's stylesheet.
  const MEASURE = "body{max-width:72ch;margin-left:auto;margin-right:auto}";
  function themeVars() {
    const cs = getComputedStyle(document.documentElement);
    const v = (n) => cs.getPropertyValue(n).trim();
    return {
      bg: v("--surface-0"), fg: v("--text-0"), dim: v("--text-1"),
      border: v("--border-0"), code: v("--surface-2"), accent: v("--accent"),
    };
  }
  const srcdoc = $derived.by(() => {
    theme.h; theme.c;
    if (!render) return "";
    const css = (render.css ?? "") + MEASURE;
    // With contents available the frame always carries them; showing or
    // hiding slides the frame (below) instead of re-rendering it, which
    // would reload the document and lose the reading position. The frame is
    // sandboxed without scripts, so its scroll can't be read or restored.
    return render.contents
      ? docContentsSrcdoc(render.html, css, themeVars(), render.contents)
      : docSrcdoc(render.html, css, themeVars());
  });
  const contentsHidden = $derived(!!render?.contents && !lib.contentsOpen);

  const parts = $derived(rel ? rel.split("/") : []);
  const fullPath = $derived(rel ? joinDocPath(root, rel) : "");

  function followLink(l) {
    linksOpen = false;
    if (l.kind === "external") { openURL(l.href); return; }
    // Resolved here, re-validated by the Go guard on render.
    const target = resolveDocRel(rel, l.href);
    if (target) selectDoc(target);
  }

  async function copyPath() {
    try {
      await navigator.clipboard.writeText(fullPath);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch { /* no clipboard permission: the path is on the breadcrumb's tooltip */ }
  }

  async function openExternally() {
    try { await openProjectDoc(root, rel); } catch (e) { error = "" + e; }
  }

  function onPopKey(e) {
    if (e.key === "Escape" && linksOpen) { e.stopPropagation(); linksOpen = false; }
  }
</script>

<section class="reader" data-testid="docs-reader">
  {#if rel}
    <!-- A click inside the sandboxed frame takes keyboard focus where this
         window can't hear it (opaque origin). A click on this bar hands it back
         to the panel, so ⌘\ and ⌘⇧H work again; focus is never pulled out of
         the frame on its own (doc-viewer spec R2.5). -->
    <div class="rbar" data-testid="docs-reader-bar" role="toolbar" tabindex="-1" onpointerup={(e) => e.currentTarget.closest('[data-testid="docs-library"]')?.focus()}>
      <span class="crumb" title={fullPath}>
        {#if parts.length > 1}{parts.slice(0, -1).join(" / ")} / {/if}<b>{parts[parts.length - 1]}</b>
      </span>
      <span class="sp"></span>
      {#if entry}
        <span class="meta">{relDocTime(entry.modTime, now)} · {Math.max(1, Math.round(entry.size / 1024))} KB</span>
      {/if}
      <button
        class="hbtn" data-testid="docs-pin-toggle" aria-pressed={pinned ? "true" : "false"}
        class:on={pinned} title={pinned ? "Unpin" : "Pin to the top of Recent"} onclick={onpin}
      >📌</button>
      {#if links.length}
        <!-- Go strips every href and the frame's origin is opaque, so the
             parent cannot see an in-frame click: the targets live here. -->
        <span class="popwrap" onkeydown={onPopKey} role="presentation">
          <button class="hbtn" aria-expanded={linksOpen} onclick={() => (linksOpen = !linksOpen)}>🔗 Links ({links.length})</button>
          {#if linksOpen}
            <ul class="pop" data-testid="docs-links">
              {#each links as l, i (l.href + ":" + i)}
                <li>
                  <button data-testid="docs-link-{i}" onclick={() => followLink(l)}>
                    <span class="ltext">{l.text || l.href}</span>
                    <span class="lkind">{l.kind === "external" ? "↗ web" : "doc"}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        </span>
      {/if}
      <button class="hbtn" data-testid="docs-copy-path" title="Copy path" onclick={copyPath}>{copied ? "Copied" : "⧉"}</button>
      <button class="hbtn" data-testid="docs-open-external" title="Open externally" onclick={openExternally}>↗</button>
    </div>

    {#if error}
      <p class="err" data-testid="docs-reader-error">{error}</p>
    {:else if !render && (loading || !root)}
      <p class="empty" data-testid="docs-reader-loading">Loading…</p>
    {:else}
      <!--
        Layer one of three. The HTML inside came from a file in a repository that
        may not be ours, and this app's Go bindings live on `window` out here.
        sandbox="" grants NOTHING: no allow-scripts, so nothing executes, and no
        allow-same-origin, so the frame's origin is opaque and the parent is
        unreachable from inside. Never add either. Layer two is the CSP that
        docSrcdoc writes into the document itself.

        Because the origin is opaque the parent cannot observe anything in here,
        including a link click or a keypress — which is why Escape does not act
        while the frame holds focus; the ✕ and ⤢ do.
      -->
      <div class="framewrap" class:shift={contentsHidden} data-testid="docs-frame-wrap" data-contents={contentsHidden ? "hidden" : "shown"}>
        <iframe data-testid="docs-frame" title={rel} sandbox={DOC_SANDBOX} {srcdoc}></iframe>
      </div>
    {/if}
  {:else}
    <p class="empty">Select a document.</p>
  {/if}
</section>

<style>
  .reader { flex: 1; display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .rbar {
    display: flex; align-items: center; gap: var(--sp-2); flex: 0 0 auto;
    padding: 8px 16px; border-bottom: 1px solid var(--border-0); font-size: var(--fs-1);
  }
  .crumb {
    flex-shrink: 1; min-width: 0; color: var(--text-2); font-family: var(--font-mono); font-size: var(--fs-0);
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .crumb b { color: var(--text-0); font-weight: 500; }
  .sp { flex: 1; }
  .meta { color: var(--text-2); white-space: nowrap; }
  .hbtn {
    white-space: nowrap; background: none; border: 1px solid transparent; color: var(--text-1);
    border-radius: var(--r-1); padding: 3px 7px; cursor: pointer; font-size: var(--fs-1);
  }
  .hbtn:hover { border-color: var(--border-0); color: var(--text-0); }
  .hbtn.on { border-color: var(--accent-dim); color: var(--text-0); }
  .popwrap { position: relative; }
  .pop {
    position: absolute; right: 0; top: calc(100% + 4px); z-index: 1; min-width: 260px; max-width: 420px;
    list-style: none; margin: 0; padding: 6px; background: var(--surface-2);
    border: 1px solid var(--border-1, var(--border-0)); border-radius: var(--r-2);
    box-shadow: 0 10px 30px oklch(0% 0 0 / 0.5);
  }
  .pop button {
    width: 100%; display: flex; justify-content: space-between; gap: var(--sp-2);
    background: none; border: 0; color: var(--text-0); cursor: pointer; text-align: left;
    padding: 5px 8px; border-radius: var(--r-1); font-size: var(--fs-1);
  }
  .pop button:hover { background: var(--surface-3); }
  .ltext { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .lkind { color: var(--text-2); font-size: var(--fs-0); white-space: nowrap; }
  .framewrap { flex: 1; display: flex; min-height: 0; overflow: hidden; }
  iframe { flex: none; width: 100%; min-height: 0; border: 0; background: var(--surface-0); }
  /* Contents hidden: its 240px column (docs.js CONTENTS_CSS) slides out of view. */
  .framewrap.shift iframe { width: calc(100% + 240px); margin-left: -240px; }
  .err { color: var(--crit); font-size: var(--fs-1); margin: var(--sp-4); }
  .empty { color: var(--text-2); font-size: var(--fs-1); margin: auto; }
</style>
