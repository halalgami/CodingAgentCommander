<script>
  // Capabilities drawer (spec §6.5): profile cards — where each job runs, what
  // leaves the Mac, folders and default — the built-ins, + New profile, and the
  // Helpers status (local state only; no network).
  import Drawer from "./Drawer.svelte";
  import LocalModelsManage from "./LocalModelsManage.svelte";
  import { app, loadProfiles, loadHelperStatus, openProfileEditor, setDefaultProfileAction } from "../stores.svelte.js";
  import { jobLines, leavesChips, blankProfile, duplicateOf } from "../profile-view.js";

  let helpers = $state([]);
  let localSection = $state(null);
  // Providers' Manage button and the helper line ask to show Local models.
  $effect(() => {
    if (!app.focusLocalModels || !localSection) return;
    requestAnimationFrame(() => localSection?.scrollIntoView({ block: "start" }));
  });
  $effect(() => { loadProfiles(); loadHelperStatus().then((h) => (helpers = h)); });

  function usage(v) {
    const n = v.folders?.length || 0;
    const parts = [];
    if (n) parts.push(`${n} folder${n === 1 ? "" : "s"}`);
    if (v.default) parts.push("default");
    return parts.join(" · ");
  }
  const slug = (n) => n.toLowerCase().replace(/[^a-z0-9]+/g, "-");
</script>

<Drawer title="CAPABILITIES" testid="drawer-capabilities" onclose={() => (app.drawer = null)}>
  <p class="intro">Profiles decide where routed sessions read images, PDFs and the web. Choose one per folder when you launch.</p>
  <ul class="cards">
    {#each app.profiles as v (v.profile.id)}
      <li class="card" data-testid="profile-card-{v.profile.id}">
        <div class="head">
          <span class="name">{v.profile.name}</span>
          {#if v.builtIn}<span class="tag">Built-in</span>{/if}
          {#if usage(v)}<span class="use" class:def={v.default} data-testid="profile-usage-{v.profile.id}">● {usage(v)}</span>{/if}
        </div>
        <ul class="jobs">
          {#each jobLines(v.profile, app.catalog) as l}<li>{l}</li>{/each}
        </ul>
        <div class="chips">
          {#each leavesChips(v.profile) as c}<span class="chip leaves">leaves Mac → {c}</span>{:else}<span class="chip local">stays on this Mac</span>{/each}
        </div>
        <div class="acts">
          {#if v.builtIn}
            <button class="ghost" data-testid="profile-view-{v.profile.id}" onclick={() => openProfileEditor(v.profile, { builtIn: true, folders: v.folders })}>View</button>
          {:else}
            <button class="ghost" data-testid="profile-edit-{v.profile.id}" onclick={() => openProfileEditor(v.profile, { folders: v.folders })}>Edit</button>
          {/if}
          <button class="ghost" data-testid="profile-duplicate-{v.profile.id}" onclick={() => openProfileEditor(duplicateOf(v.profile))}>Duplicate</button>
          {#if !v.default}
            <button class="ghost" data-testid="profile-default-{v.profile.id}" onclick={() => setDefaultProfileAction(v.profile.id)}>Set as default</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
  <button class="new" data-testid="new-profile" onclick={() => openProfileEditor(blankProfile())}>+ New profile</button>

  <h3>Helpers</h3>
  <ul class="helpers" data-testid="helpers-status">
    {#each helpers as h (h.name)}
      <li data-testid="helper-{slug(h.name)}" class={h.state}>
        <span class="dot" aria-hidden="true"></span>
        {#if h.name === "Local models"}
          <button class="hn link" onclick={() => localSection?.scrollIntoView({ block: "start" })}>{h.name}</button>
        {:else}
          <span class="hn">{h.name}</span>
        {/if}
        <span class="hd">{h.detail}</span>
      </li>
    {/each}
  </ul>

  <section bind:this={localSection} data-testid="local-models-section">
    <h3>Models on this Mac</h3>
    <LocalModelsManage />
  </section>
</Drawer>

<style>
  .link { background: none; border: 0; padding: 0; font: inherit; color: inherit; text-decoration: underline dotted; cursor: pointer; }
  .intro { color: var(--text-2); font-size: var(--fs-0); margin: 0 0 var(--sp-2); }
  .cards, .jobs, .helpers { list-style: none; margin: 0; padding: 0; }
  .cards { display: flex; flex-direction: column; gap: var(--sp-2); }
  .card { border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 8px 10px; background: var(--surface-1); }
  .head { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .name { color: var(--text-0); font-weight: 600; font-size: var(--fs-1); }
  .tag { font-size: var(--fs-0); color: var(--text-2); border: 1px solid var(--border-0); border-radius: var(--r-1, 3px); padding: 0 4px; }
  .use { font-size: var(--fs-0); color: var(--text-2); margin-left: auto; }
  .use.def { color: var(--accent); }
  .jobs { margin: 6px 0; font-size: var(--fs-0); color: var(--text-1); display: flex; flex-direction: column; gap: 2px; }
  .chips { display: flex; gap: 4px; flex-wrap: wrap; }
  .chip { font-size: var(--fs-0); border-radius: 999px; padding: 0 7px; border: 1px solid var(--border-0); }
  .chip.leaves { color: var(--text-1); }
  .chip.local { color: var(--text-2); }
  .acts { display: flex; gap: 4px; margin-top: 6px; }
  .ghost, .new {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 3px 8px; cursor: pointer; font-size: var(--fs-0);
  }
  .ghost:hover, .new:hover { color: var(--text-0); background: var(--surface-3); }
  .new { margin-top: var(--sp-2); width: 100%; padding: 6px; }
  h3 { font-size: var(--fs-0); letter-spacing: 0.08em; color: var(--text-2); margin: var(--sp-3) 0 var(--sp-1); text-transform: uppercase; }
  .helpers li { display: grid; grid-template-columns: 10px auto 1fr; gap: 6px; align-items: baseline; font-size: var(--fs-0); padding: 3px 0; }
  .dot { width: 7px; height: 7px; border-radius: 50%; background: var(--text-2); }
  .ready .dot { background: var(--ok, #3c9); }
  .needs-setup .dot { background: var(--warn, #d93); }
  .unavailable .dot { background: var(--crit); }
  .stopped .dot { background: var(--text-2); }
  .hn { color: var(--text-0); }
  .hd { color: var(--text-2); }
</style>
