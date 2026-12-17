<script>
  import Drawer from "./Drawer.svelte";
  import Select from "./Select.svelte";
  import { app, SETTINGS_TABS, companionSetKind } from "../stores.svelte.js";
  import { theme, applyAccent, resetAccent } from "../theme/theme.svelte.js";
  import { prefs, setPref } from "../prefs.svelte.js";
  import { replayIntro } from "./BootIntro.svelte";
  import HistorySettings from "./HistorySettings.svelte";
  import { LocalSettings, SetLocalSettings } from "../../../wailsjs/go/main/App.js";
  import AsturlabSettings from "./AsturlabSettings.svelte";
  import RaidHeroines from "../raid/RaidHeroines.svelte";
  import MotionLoops from "../companion/MotionLoops.svelte";
  import PackPicker from "../companion/PackPicker.svelte";
  import { rooms } from "../rooms/rooms.svelte.js";

  const scrollbackOpts = [1000, 5000, 10000, 50000].map((n) => ({ value: n, label: n >= 1000 ? `${n / 1000}k lines` : `${n}` }));
  const maxColsOpts = [
    { value: 100, label: "100 cols" }, { value: 120, label: "120 cols" },
    { value: 140, label: "140 cols" }, { value: 0, label: "unlimited" },
  ];
  const uiScaleOpts = [90, 100, 110, 125].map((n) => ({ value: n, label: `${n}%` }));
  const kindOpts = [
    { value: "panel", label: "Sidebar companion" },
    { value: "off", label: "Off" },
  ];
  const TAB_LABELS = { look: "Look", terminal: "Terminal", sessions: "Sessions", companion: "Companion", raid: "Raid" };

  let tabEls = $state({});

  // Roving focus per the WAI-ARIA tabs pattern: arrows wrap, Home/End jump,
  // and moving selects (automatic activation — every panel is cheap).
  function tabKey(e) {
    const i = SETTINGS_TABS.indexOf(app.settingsTab);
    const n = SETTINGS_TABS.length;
    const to = { ArrowRight: (i + 1) % n, ArrowLeft: (i - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    app.settingsTab = SETTINGS_TABS[to];
    tabEls[app.settingsTab]?.focus();
  }

  // Phase D: whether a model on this Mac may start the user's own Ollama
  // without asking first.
  let localStartWithout = $state(false);
  $effect(() => {
    if (app.settingsTab !== "sessions") return;
    LocalSettings().then((v) => { localStartWithout = !!v?.startWithoutAsking; }).catch(() => {});
  });
  async function setLocalStart(on) {
    localStartWithout = on;
    try { await SetLocalSettings({ startWithoutAsking: on }); } catch {}
  }
</script>

<Drawer title="SETTINGS" testid="drawer-settings" onclose={() => (app.drawer = null)}>
  <div class="tabs" role="tablist" aria-label="Settings sections">
    {#each SETTINGS_TABS as t (t)}
      <button role="tab" id={"settings-tab-" + t} data-testid={"settings-tab-" + t}
        aria-selected={app.settingsTab === t} aria-controls="settings-panel"
        tabindex={app.settingsTab === t ? 0 : -1} class:on={app.settingsTab === t}
        bind:this={tabEls[t]} onclick={() => (app.settingsTab = t)} onkeydown={tabKey}>
        {TAB_LABELS[t]}
      </button>
    {/each}
  </div>

  <div role="tabpanel" id="settings-panel" aria-labelledby={"settings-tab-" + app.settingsTab}>
  {#if app.settingsTab === "look"}
    <h3>Accent</h3>
    <div class="swatch" style="background: var(--accent)"></div>
    <label>
      Hue <span class="mono">{Math.round(theme.h)}°</span>
      <input type="range" min="0" max="360" step="1" value={theme.h}
        data-testid="accent-hue" oninput={(e) => applyAccent(Number(e.target.value), theme.c)} />
    </label>
    <label>
      Vividness <span class="mono">{theme.c.toFixed(3)}</span>
      <input type="range" min="0.02" max="0.17" step="0.005" value={theme.c}
        data-testid="accent-chroma" oninput={(e) => applyAccent(theme.h, Number(e.target.value))} />
    </label>
    <button data-testid="accent-reset" onclick={resetAccent}>Reset to Amber Deck</button>
    <h3>Layout</h3>
    <label class="row">UI scale
      <Select testid="uiscale-select" options={uiScaleOpts} value={prefs.uiScale}
        onchange={(v) => setPref("uiScale", v)} />
    </label>
    <p class="dim">Sidebar width: <span class="mono">{prefs.sidebarW}px</span> — drag the divider.</p>
    <h3>Motion</h3>
    <label class="check">
      <input type="checkbox" data-testid="ambient-motion-toggle" checked={prefs.ambientMotion}
        onchange={(e) => setPref("ambientMotion", e.target.checked)} />
      Ambient motion
      <span class="dim">off leaves transition-only motion</span>
    </label>
    <label class="check">
      <input type="checkbox" data-testid="dash-motion-toggle" checked={prefs.dashMotion}
        onchange={(e) => setPref("dashMotion", e.target.checked)} />
      Dashboard motion
      <span class="dim">off keeps the dashboard still; Auto also stills on Low Power and reduced motion</span>
    </label>
    <label>
      Notice dwell <span class="mono">{prefs.noticeSeconds.toFixed(1)}s</span>
      <input type="range" min="2" max="15" step="0.5" value={prefs.noticeSeconds}
        data-testid="notice-seconds"
        oninput={(e) => setPref("noticeSeconds", Number(e.target.value))} />
    </label>
    <label class="check">
      <input type="checkbox" data-testid="scanlines-toggle" checked={prefs.scanlines}
        onchange={(e) => setPref("scanlines", e.target.checked)} />
      Scanlines
      <span class="dim">off by default</span>
    </label>
  {:else if app.settingsTab === "terminal"}
    <h3>Terminal</h3>
    <label>
      Font size <span class="mono">{prefs.fontSize}px</span>
      <input type="range" min="11" max="20" step="1" value={prefs.fontSize}
        data-testid="font-size" oninput={(e) => setPref("fontSize", Number(e.target.value))} />
    </label>
    <label class="row">Scrollback
      <Select testid="scrollback-select" options={scrollbackOpts} value={prefs.scrollback}
        onchange={(v) => setPref("scrollback", v)} />
    </label>
    <label class="row">Width cap
      <Select testid="maxcols-select" options={maxColsOpts} value={prefs.maxCols}
        onchange={(v) => setPref("maxCols", v)} />
    </label>
  {:else if app.settingsTab === "sessions"}
    <h3>Sessions</h3>
    <label class="check">
      <input type="checkbox" data-testid="rc-auto-toggle" checked={prefs.rcAutoEnable}
        onchange={(e) => setPref("rcAutoEnable", e.target.checked)} />
      Enable remote control on launch
      <span class="dim">native Anthropic sessions only</span>
    </label>
    <label class="check">
      <input type="checkbox" data-testid="local-start-toggle" checked={localStartWithout}
        onchange={(e) => setLocalStart(e.target.checked)} />
      Start Ollama without asking
      <span class="dim">when a model on this Mac needs it</span>
    </label>
    <HistorySettings />
    <AsturlabSettings />
    <h3>Rooms</h3>
    <button data-testid="settings-machines" onclick={() => { app.drawer = null; rooms.machines = "list"; }}>Machines &amp; network…</button>
  {:else if app.settingsTab === "companion"}
    <h3>Companion</h3>
    <!-- Mutually exclusive, and the exclusivity is enforced in Go at
         overlay-creation time: a frontend-only check would allow two pollers
         to exist during the transition (spec §6.1). -->
    <label class="row">Kind
      <!-- Fixed width: in a flex row the Select shrinks to its label ("Off"),
           and its menu, which matches the trigger, then clipped the options. -->
      <span class="kind"><Select testid="companion-kind-select" options={kindOpts} value={app.companionCfg.kind}
        onchange={(v) => companionSetKind(v)} /></span>
    </label>
    {#if app.companionCfg.kind === "panel"}
      <PackPicker />
      {#if app.companionWarnings.length}
        <!-- Go returns {pack, warnings[]} and never fails the app; the list lives
             in Go so it survives this drawer being closed at load time (§5.10). -->
        <ul class="warnings" data-testid="companion-warnings">
          {#each app.companionWarnings as w, i (i)}<li>{w}</li>{/each}
        </ul>
      {/if}
      {#if app.companionPack}
        <MotionLoops />
      {/if}
    {/if}
  {:else if app.settingsTab === "raid"}
    <h3>Raid heroines</h3>
    <RaidHeroines />
  {/if}
  </div>
  <footer>
    <p class="dim">Commander — Claude Code fleet control</p>
    <button class="ghost" data-testid="replay-intro" onclick={() => { app.drawer = null; replayIntro(); }}>
      Replay intro
    </button>
  </footer>
</Drawer>

<style>
  .tabs {
    display: flex; gap: 2px; margin: calc(-1 * var(--sp-2)) 0 var(--sp-4);
    border-bottom: 1px solid var(--border-0);
  }
  .tabs button[role="tab"] {
    background: none; border: 0; border-bottom: 2px solid transparent; border-radius: 0;
    color: var(--text-2); padding: 6px 8px; margin-bottom: -1px; white-space: nowrap;
  }
  .tabs button[role="tab"]:hover { background: none; color: var(--text-1); }
  .tabs button[role="tab"].on { color: var(--text-0); border-bottom-color: var(--accent); }
  .tabs button[role="tab"]:focus-visible { outline: 1px solid var(--accent-dim); outline-offset: -1px; }
  h3 {
    font-size: var(--fs-1); letter-spacing: 0.1em; color: var(--text-1);
    margin: var(--sp-4) 0 var(--sp-2); text-transform: uppercase;
  }
  [role="tabpanel"] > h3:first-child { margin-top: 0; }
  .swatch { height: 40px; border-radius: var(--r-2); margin-bottom: var(--sp-3); border: 1px solid var(--border-0); }
  label { display: block; margin-bottom: var(--sp-3); font-size: var(--fs-1); color: var(--text-1); }
  .row { display: flex; align-items: center; justify-content: space-between; gap: var(--sp-3); margin-bottom: var(--sp-3); }
  .kind { width: 13em; flex: none; }
  .check { display: flex; align-items: center; gap: var(--sp-2); }
  .warnings {
    margin: 0 0 var(--sp-3); padding-left: var(--sp-4);
    color: var(--warn); font-size: var(--fs-0); line-height: 1.5;
  }
  .mono { font-family: var(--font-mono); color: var(--text-0); }
  input[type="range"] { width: 100%; margin-top: var(--sp-2); accent-color: var(--accent); }
  button {
    background: var(--surface-2); color: var(--text-0); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 10px; cursor: pointer; font-size: var(--fs-1);
  }
  button:hover { background: var(--surface-3); }
  footer {
    margin-top: var(--sp-5); padding-top: var(--sp-3); border-top: 1px solid var(--border-0);
    display: flex; justify-content: space-between; align-items: center;
  }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
  .ghost { background: none; border: 0; color: var(--text-1); }
</style>
