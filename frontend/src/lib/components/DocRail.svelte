<script>
  // Reading mode's collapsed list: a thin rail with the list toggle (≡) and,
  // for documents with three or more headings, the contents toggle (☰).
  import { lib, toggleList, toggleContents } from "../docview.svelte.js";
  import { showContents } from "../docs.js";
</script>

<nav class="rail" data-testid="docs-rail" aria-label="Documents rail">
  <button
    class="rbtn" data-testid="docs-rail-list" title="Show the document list (⌘\)"
    aria-label="Show the document list" onclick={toggleList}
  >≡</button>
  {#if showContents(lib.headings)}
    <button
      class="rbtn" class:on={lib.contentsOpen} data-testid="docs-rail-contents"
      aria-pressed={lib.contentsOpen ? "true" : "false"}
      title={lib.contentsOpen ? "Hide contents" : "Show contents"} onclick={toggleContents}
    >☰</button>
  {/if}
</nav>

<style>
  .rail {
    width: 44px; flex-shrink: 0; box-sizing: border-box; display: flex; flex-direction: column;
    align-items: center; gap: 6px; padding: 10px 0; border-right: 1px solid var(--border-0);
  }
  .rbtn {
    width: 30px; height: 30px; background: none; border: 1px solid transparent; color: var(--text-1);
    border-radius: var(--r-1); cursor: pointer; font-size: var(--fs-2);
  }
  .rbtn:hover { border-color: var(--border-0); color: var(--text-0); }
  .rbtn.on { border-color: var(--accent-dim); color: var(--text-0); }
</style>
