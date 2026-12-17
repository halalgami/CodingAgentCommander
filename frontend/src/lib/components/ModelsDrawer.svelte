<script>
  import GroupCaret from "./GroupCaret.svelte";
  import Drawer from "./Drawer.svelte";
  import { catalogGroups, toggleProviderGroup } from "../modelGroupState.svelte.js";
  import { discoverRowState } from "../ollama-discover.js";
  import { app, addModel, removeModel, setModelAutoContinue, toast, discoverBedrock, discoverZen, discoverOllama, refreshNativeModels, providerLabel } from "../stores.svelte.js";
  import { autoTitle } from "../autocont.js";

  // per-section state, keyed by provider type
  let disc = $state({});        // type -> [{id,label,upstream?,region?}]
  let discSel = $state({});     // type -> {id: bool}
  let discBusy = $state({});    // type -> bool
  let secErr = $state({});      // type -> inline error
  let manual = $state({});      // type -> manual upstream/id input
  // Bedrock discovery scope: "geo" (default) or "global". Resets to geo each
  // time the drawer opens — the residency-safe choice is never remembered away.
  let bedrockScope = $state("geo");
  // geoName names the geo option for the provider's region: "US" for us-*.
  function geoName(region) {
    const r = region || "us-east-1";
    if (r.startsWith("us-gov-")) return "US GovCloud";
    if (r.startsWith("us-")) return "US";
    if (r.startsWith("eu-")) return "EU";
    if (r.startsWith("ap-")) return "APAC";
    return "Geo";
  }
  let native = $state({ id: "", label: "" });

  const definedProviders = $derived(app.providers.filter((p) => p.defined));
  const undefinedProviders = $derived(app.providers.filter((p) => !p.defined));

  async function remove(id) {
    try { await removeModel(id); } catch (e) { secErr.list = "" + e; }
  }

  // Ollama discovery helpers (phase B): which rows can be added, and the
  // retired rows the user can clear in one go.
  const ollamaUpstreams = $derived((app.catalog || []).filter((m) => m.provider === "ollama-cloud").map((m) => m.upstream));
  const retiredOllama = $derived((app.catalog || []).filter((m) => m.provider === "ollama-cloud" && m.retired));
  function rowState(p, m) {
    return p.type === "ollama-cloud" ? discoverRowState(m, ollamaUpstreams)
      : { disabled: false, reason: "", badges: [], added: false };
  }
  function selectable(p, m) { const s = rowState(p, m); return !s.disabled && !s.added; }
  function newCount(p) { return (disc[p.type] || []).filter((m) => selectable(p, m)).length; }
  // In-app confirmation: Wails on macOS silently cancels window.confirm.
  let confirmRetired = $state(false);
  async function removeAllRetired() {
    confirmRetired = false;
    for (const m of retiredOllama.slice()) {
      try { await removeModel(m.id); } catch (e) { secErr.list = "" + e; return; }
    }
  }

  async function addNative() {
    secErr.anthropic = "";
    try {
      await addModel({ id: native.id, label: native.label, provider: "anthropic",
        upstream: "", apiBase: "", keyEnv: "", region: "" });
      native = { id: "", label: "" };
    } catch (e) { secErr.anthropic = "" + e; }
  }

  // Native models refresh on their own at launch and once a day; this is the
  // "a model shipped this morning and I want it now" path.
  async function refreshNative() {
    secErr.anthropic = ""; discBusy.anthropic = true;
    try { await refreshNativeModels(); } catch (e) { secErr.anthropic = "" + e; }
    discBusy.anthropic = false;
  }

  async function discover(p) {
    secErr[p.type] = ""; discBusy[p.type] = true; disc[p.type] = []; discSel[p.type] = {};
    try {
      if (p.type === "bedrock") {
        disc[p.type] = await discoverBedrock(p.region, bedrockScope);
        if (!disc[p.type].length) secErr[p.type] = "No invokable tool-capable models found (enable model access in the AWS console).";
      } else if (p.type === "ollama-cloud") {
        // The backend already computed id and upstream — deriving them here
        // would mangle the colons in tags like gpt-oss:120b.
        disc[p.type] = await discoverOllama();
        if (!disc[p.type].length) secErr[p.type] = "No models returned.";
      } else {
        disc[p.type] = (await discoverZen()).map((m) => ({ ...m, upstream: "openai/" + m.id }));
        if (!disc[p.type].length) secErr[p.type] = "No models returned.";
      }
    } catch (e) { secErr[p.type] = "" + e; }
    discBusy[p.type] = false;
  }

  async function addSelected(p) {
    secErr[p.type] = "";
    try {
      for (const m of disc[p.type] || []) {
        if (!discSel[p.type]?.[m.id]) continue;
        await addModel({ id: m.id, label: m.label, provider: p.type,
          upstream: m.upstream, apiBase: "", keyEnv: "",
          region: m.region || "",
          maxInputTokens: m.maxInputTokens || m.contextLength || 0, maxOutputTokens: m.maxOutputTokens || 0,
          thinkingLevels: m.thinkingLevels || [], thinkingDefault: m.thinkingDefault || "",
          capabilities: m.capabilities || (p.type === "bedrock"
            ? ["tools"].concat(m.vision ? ["vision"] : []) : []) });
      }
      disc[p.type] = []; discSel[p.type] = {};
    } catch (e) { secErr[p.type] = "" + e; }
  }

  async function addManual(p) {
    secErr[p.type] = "";
    const up = (manual[p.type] || "").trim();
    if (!up) return;
    const id = up.replace(/^(openai|bedrock)\//, "").replace(/^converse\//, "").replace(/[.:\/ ]/g, "-").toLowerCase();
    try {
      await addModel({
        id,
        // For ollama-cloud, match the label discovery would have produced
        // (Ollama · <typed name>) — otherwise the same model gets two
        // different labels depending on which path added it, since `id`
        // here is a locally mangled string, not the canonical catalog id.
        label: p.type === "ollama-cloud" ? "Ollama · " + up : id,
        provider: p.type,
        upstream: p.type === "opencode-go" && !up.includes("/") ? "openai/" + up : up,
        // For ollama-cloud the backend overwrites `id` with the canonical
        // derivation, so the mangled local `id` above is inert there.
        apiBase: "", keyEnv: "", region: "" });
      manual[p.type] = "";
    } catch (e) { secErr[p.type] = "" + e; }
  }

  function allDiscovered(p) {
    const list = (disc[p.type] || []).filter((m) => selectable(p, m));
    return list.length > 0 && list.every((m) => discSel[p.type]?.[m.id]);
  }

  function toggleAllDiscovered(p, checked) {
    const sel = {};
    for (const m of disc[p.type] || []) sel[m.id] = checked && selectable(p, m);
    discSel[p.type] = sel;
  }
</script>

<Drawer title="MODELS" testid="drawer-models" onclose={() => (app.drawer = null)}>
  <ul class="catalog">
    {#each catalogGroups(app.catalog) as g (g.provider)}
      {#if !g.single}
        <li class="grouphdr">
          <button type="button" aria-expanded={!g.collapsed} onclick={() => toggleProviderGroup(g.provider)}>
            <GroupCaret collapsed={g.collapsed} />
            <span class="name">{g.label}</span>
            <span class="count">{g.count}</span>
          </button>
        </li>
      {/if}
      {#if !g.collapsed}
        {#each g.models as m (m.id)}
          <li class="model">
            <span>{m.displayLabel || m.id}</span>
            {#if m.retired}<span class="retired" data-testid="model-retired-{m.id}">No longer served by Ollama (at last Discover)</span>{/if}
            <span class="acts">
              <button class="icon auto" class:default={!m.autoContinueSet} data-testid="model-autocont-{m.id}"
                aria-pressed={m.autoContinue} disabled={!m.autoContinueReady} title={autoTitle(m)}
                onclick={() => setModelAutoContinue(m.id, !m.autoContinue).catch((e) => toast("" + e, "error"))}>↻</button>
              <button class="icon" title="Remove" onclick={() => remove(m.id)}>✕</button>
            </span>
          </li>
        {/each}
      {/if}
    {/each}
  </ul>
  {#if secErr.list}<p class="err">{secErr.list}</p>{/if}

  <section data-testid="models-section-anthropic">
    <h3>Anthropic (native)</h3>
    <div class="form">
      <button data-testid="refresh-native"
        disabled={discBusy.anthropic} onclick={refreshNative}>
        {discBusy.anthropic ? "Checking…" : "Check for new models"}
      </button>
      <p class="dim hint">Checked automatically at launch and once a day.</p>
      <input data-testid="add-model-id" placeholder="model id e.g. claude-sonnet-5" bind:value={native.id} />
      <input placeholder="label" bind:value={native.label} />
      <button class="primary" data-testid="add-model-submit" onclick={addNative}>Add model</button>
      {#if secErr.anthropic}<p class="err" data-testid="add-model-error">{secErr.anthropic}</p>{/if}
    </div>
  </section>

  {#each definedProviders as p (p.type)}
    <section data-testid="models-section-{p.type}">
      <h3>{providerLabel(p.type)}
        {#if p.type === "ollama-cloud" && disc[p.type]?.length && newCount(p)}<span class="newcount" data-testid="ollama-new-count">{newCount(p)} new</span>{/if}
      </h3>
      {#if p.type === "ollama-cloud" && retiredOllama.length}
        <button class="danger" data-testid="remove-all-retired" onclick={() => (confirmRetired = true)}>Remove all retired ({retiredOllama.length})</button>
        {#if confirmRetired}
          <div class="confirmbox" data-testid="remove-retired-confirm">
            <p>Remove {retiredOllama.length} model(s) Ollama no longer lists?</p>
            <ul>{#each retiredOllama as m (m.id)}<li class="mono">{m.displayLabel || m.label || m.id}</li>{/each}</ul>
            <button class="danger" data-testid="remove-retired-yes" onclick={removeAllRetired}>Remove</button>
            <button data-testid="remove-retired-no" onclick={() => (confirmRetired = false)}>Cancel</button>
          </div>
        {/if}
      {/if}
      {#if p.type === "ollama-local"}
        <p class="dim" data-testid="models-local-hint">Models on this Mac are added, tested and removed in Capabilities → Models on this Mac.</p>
        <button data-testid="models-open-local" onclick={() => { app.drawer = "capabilities"; app.focusLocalModels++; }}>Open Models on this Mac</button>
      {:else}
      <div class="form">
        {#if p.type === "bedrock"}
          <!-- Which cross-region profiles Discover offers. Geo keeps requests in
               the region's geography (US for us-*); Global may route to any
               commercial Region. Models already added keep the profile they
               were added with. -->
          <label class="scope" title="Geo keeps requests inside the region's geography. Global may route them to any commercial AWS Region.">
            Cross-region
            <select data-testid="discover-scope-bedrock" bind:value={bedrockScope}
              onchange={() => { disc.bedrock = []; discSel.bedrock = {}; }}>
              <option value="geo">{geoName(p.region)} (default)</option>
              <option value="global">Global</option>
            </select>
          </label>
        {/if}
        <button data-testid="discover-{p.type}"
          disabled={discBusy[p.type]} onclick={() => discover(p)}>
          {discBusy[p.type] ? "Discovering…" : "Discover models"}
        </button>
        {#if disc[p.type]?.length}
          <div class="disclist">
            <label class="discrow select-all">
              <input type="checkbox" data-testid="discover-select-all-{p.type}"
                checked={allDiscovered(p)}
                onchange={(e) => toggleAllDiscovered(p, e.currentTarget.checked)} />
              <span>Select all</span>
            </label>
            {#each disc[p.type] as m (m.id)}
              {@const st = rowState(p, m)}
              <label class="discrow" class:anthropic={m.anthropic} class:off={st.disabled || st.added} title={st.reason}>
                <input type="checkbox" bind:checked={discSel[p.type][m.id]} disabled={st.disabled || st.added} />
                <span>{m.label}</span>
                {#each st.badges as b (b)}<span class="badge">{b}</span>{/each}
                {#if st.added}<span class="dimtag">added</span>{/if}
                {#if st.disabled}<span class="dimtag">{st.reason}</span>{/if}
              </label>
            {/each}
            <button onclick={() => addSelected(p)}>Add selected</button>
          </div>
        {/if}
        <details>
          <summary class="dim">Add manually</summary>
          <input data-testid="manual-upstream-{p.type}"
            placeholder={p.type === "bedrock"
              ? "bedrock/us.anthropic.claude-…"
              : p.type === "ollama-cloud"
                ? "model name e.g. glm-5.3"
                : "model id e.g. glm-5.2"}
            bind:value={manual[p.type]}
            onkeydown={(e) => e.key === "Enter" && addManual(p)} />
        </details>
        {#if secErr[p.type]}<p class="err">{secErr[p.type]}</p>{/if}
      </div>
      {/if}
    </section>
  {/each}

  {#each undefinedProviders as p (p.type)}
    <p class="dim hint" data-testid="models-hint-{p.type}">
      Define {providerLabel(p.type)} in Providers to add its models.
    </p>
  {/each}
</Drawer>

<style>
  .scope { display: flex; align-items: center; gap: var(--sp-2); }
  .catalog { list-style: none; margin: 0 0 var(--sp-4); padding: 0; }
  .catalog li {
    display: flex; justify-content: space-between; align-items: center;
    padding: var(--sp-1) 0; border-bottom: 1px solid var(--border-0); font-size: var(--fs-1);
  }
  .catalog .grouphdr { border-bottom: 0; padding: var(--sp-2) 0 var(--sp-1); }
  .catalog .grouphdr button {
    width: 100%; display: flex; align-items: center; gap: var(--sp-1);
    background: none; border: 0; cursor: pointer; padding: 0;
    color: var(--text-2); font-size: var(--fs-0);
    letter-spacing: 0.08em; text-transform: uppercase;
  }
  .catalog .grouphdr button { padding: 3px 4px; border-radius: var(--r-2); }
  .catalog .grouphdr button:hover { background: var(--surface-3); }
  .catalog .grouphdr .name { flex: 1; text-align: left; }
  .catalog .grouphdr .count { font-variant-numeric: tabular-nums; }
  .catalog li.model { padding-left: var(--sp-2); }
  .acts { display: flex; gap: var(--sp-1); }
  .icon.auto, .icon.auto:hover { color: var(--text-2); }
  .icon.auto[aria-pressed="true"] { color: var(--accent); }
  .icon.auto.default { opacity: 0.55; }
  .icon.auto:disabled { opacity: 0.3; cursor: default; }
  h3 { font-size: var(--fs-1); letter-spacing: 0.1em; color: var(--text-1); margin: 0 0 var(--sp-2); }
  section { margin-bottom: var(--sp-4); }
  .hint { margin: var(--sp-2) 0; }
  details summary { cursor: pointer; font-size: var(--fs-0); }
  .form { display: flex; flex-direction: column; gap: var(--sp-2); }
  input:not([type="checkbox"]) {
    background: var(--surface-2); color: var(--text-0);
    border: 1px solid var(--border-0); border-radius: var(--r-2); padding: 6px 8px;
  }
  input:focus { outline: none; border-color: var(--accent-dim); }
  button {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1);
  }
  button:hover:not(:disabled) { background: var(--surface-3); }
  button:disabled { opacity: 0.6; cursor: default; }
  .primary { background: var(--accent); color: var(--on-accent); border: 0; font-weight: 600; }
  .primary:hover { background: var(--accent-hover); }
  .icon { background: none; border: 0; color: var(--text-1); padding: 2px 4px; }
  .icon:hover { color: var(--crit); }
  .disclist {
    display: flex; flex-direction: column; gap: 2px; max-height: 200px; overflow-y: auto;
    background: var(--surface-0); border-radius: var(--r-2); padding: var(--sp-2);
  }
  .discrow { display: flex; align-items: center; gap: var(--sp-2); font-size: var(--fs-0); color: var(--text-1); cursor: pointer; }
  .discrow.anthropic span { color: var(--accent); }
  .discrow.off { opacity: 0.6; cursor: default; }
  .discrow .badge { font-size: 10px; padding: 0 5px; border-radius: 8px; border: 1px solid var(--border-0); color: var(--text-1); }
  .discrow .dimtag { color: var(--text-2); font-size: 10px; }
  .newcount { margin-left: var(--sp-2); font-size: var(--fs-0); color: var(--accent); font-weight: 400; }
  .retired { color: var(--warn); font-size: var(--fs-0); margin-left: var(--sp-2); }
  .confirmbox { border: 1px solid var(--border-0); border-radius: var(--r-2); padding: var(--sp-2); margin: var(--sp-2) 0; font-size: var(--fs-1); }
  .confirmbox p { margin: 0 0 var(--sp-1); }
  .confirmbox ul { margin: 0 0 var(--sp-2); padding-left: var(--sp-4); color: var(--text-1); }
  .discrow.select-all { padding-bottom: var(--sp-1); margin-bottom: 2px; border-bottom: 1px solid var(--border-0); font-weight: 600; }
  .err { color: var(--crit); font-size: var(--fs-1); margin: 0; }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
</style>
