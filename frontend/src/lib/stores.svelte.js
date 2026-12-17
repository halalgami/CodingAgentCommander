// Shared app state ($state proxies) + all Wails-calling actions. Components
// never import wailsjs directly. Every action that can fail in a plain
// browser (no Wails runtime) catches and no-ops, keeping the shell mountable.
import { retiredLaunchWarning } from "./ollama-discover.js";
import { launchableModels } from "./modelGroups.js";
import { localStartKind } from "./local-start.js";
import {
  Config, LaunchSession, ResumeSession, LastChat, ChatLog, ListSessions, SelectSession, PickFolder,
  KillSession, RenameSession, SessionStats, KeyStatus, SetKey, ClearKey,
  Models, AddModel, RemoveModel, SetModelAutoContinue, SwapModel, DiscoverBedrockModels,
  DiscoverZenModels, DiscoverOllamaModels, ListProviders, AddProvider, RemoveProvider,
  EnableRemoteControl, PlanUsage, RefreshModels,
  GetCompanionConfig,
  SetCompanionKind, LoadCompanionPack, PickCompanionPack, ClearCompanionPack,
  CompanionState,
  GetBuildInfo, LitellmRuntimeStatus, InstallLitellmRuntime,
  DependencyStatus, InstallPwsh,
  LedgerStatus, SetLedgerConsent, SetLedgerExcluded, ForgetProject, DeleteLedger, DashSnapshot, SetLiveFocus,
  ListProfiles, LaunchProfile, ProfileSummary, SaveProfile, DeleteProfile, SetDefaultProfile, HelperStatus,
} from "../../wailsjs/go/main/App.js";
import { BrowserOpenURL, EventsOn } from "../../wailsjs/runtime/runtime.js";
import { migrateHistoryOnce } from "./history.js";
import { prefs } from "./prefs.svelte.js";
import { forget } from "./termbus.js";
import { listSessionDocs } from "./projectdocs.js";
import { computeFirstRunOfDay } from "./dayRollover.js";
import { parsePreflight } from "./preflight.js";

// How long a latched app-level error stays attributed to a session. Generic
// on purpose — this file has a public-override copy, and a feature-named
// constant here would trip the export's content grep on the public copy.
// Kept numerically in sync with the sidebar figure's own ERROR_TTL_MS by
// convention, not by import — the two live on opposite sides of the export
// boundary, so nothing can import across it.
export const ERROR_TTL_MS = 30000;

export const app = $state({
  models: [], catalog: [], keys: [], providers: [],
  sessions: [], stats: {}, finished: {},
  ledger: { status: null, projects: [] },
  sessionKey: "", view: "home", quotaPct: null, selectedModel: "", folder: "",
  profiles: [],            // ProfileView[] from ListProfiles (Capabilities drawer, launch panel)
  profileEdit: null,       // null | { profile, builtIn, folders } — drives the profile editor drawer
  launching: null,         // null | { folder, resume } while a launch is in flight (pending card)
  selectedProfile: "",     // capability profile for a routed launch ("" = the folder's)
  rememberProfile: false,  // "Remember for this folder"
  drawer: null,            // null | "providers" | "models" | "settings" | "usage" | "history"
  settingsTab: "look",     // last Settings tab; kept until the app quits
  launchConfirm: null,     // null | { folder, modelID, missing, last } — drives LaunchConfirmModal
  retiredWarn: null,
  localStart: null,        // null | { kind: "app"|"cli", retry } — drives LocalStartModal (Phase D)
  localLoading: "",
  localInstallOpen: false, // LocalOllamaInstall modal
  localAddOpen: false,     // LocalModelModal
  localAddHidden: false,   // the add window hidden while its download or check runs
  localAddStatus: "",      // one line on that hidden download or check
  focusLocalModels: 0,     // bumped to scroll Capabilities to Local models
  localInstallDone: 0,     // bumped when the runtime install finishes        // "Loading <model> into memory…" while a local model warms up       // null | { warning, modelID, resumeID } — drives RetiredWarnModal
  chatLog: null,           // null | { folder, info, modelID, msgs, error } — drives ChatLogView
  about: false,            // About modal open?
  paletteOpen: false,
  docChanged: {},          // windowID -> count of docs changed since that session started (card badge)
  launchError: "",
  preflight: null,         // null | blocked pre-launch check + how to retry — drives PreflightModal
  // LiteLLM first-run installer. null = closed; object = open, driving
  // LitellmRuntimeModal: { python, canInstall, running, log[], error, done }.
  litellmInstall: null,
  // Companion config (Go-owned; mirrored here for the Settings panel). `kind`
  // is authoritative and mutually exclusive: "avatar" | "panel" | "off".
  companionCfg: {
    enabled: true, kind: "off", size: 340, opacity: 1,
    jiggle: { hair: 1, bust: 1, skirt: 1 }, modelPath: "", packPath: "",
  },
  // Sidebar-companion runtime state. companionPack === null means "no pack
  // configured", which is the branch that shows the set-up affordance rather
  // than a placeholder figure.
  companionPack: null,
  companionWarnings: [],
  companionState: {
    sessions: [], selected: "", running: 0, finished: 0, finishSeq: 0, lastFinished: "",
  },
  // Latched app:error timestamp, attributed to whichever session is selected
  // when it fires (and cleared once ERROR_TTL_MS has passed — see refresh()).
  // reportError already emits app:error to the deck, so this needs no new Go
  // state and no binding regeneration.
  errorMs: 0,
  // True for the whole session iff this is the first app start of the local
  // calendar day (see dayRollover.js), set once in loadAll(). Generic name
  // and location for the same reason as errorMs above.
  firstRunOfDay: false,
  // External-tool preflight: the last DependencyStatus() snapshot (tmux, pwsh,
  // claude), and null | { running, log[], error, done } driving
  // DependenciesModal. Kept separate so the sidebar can show the tool state
  // without the modal being open.
  deps: [],
  depsModal: null,
});

export const toasts = $state([]);
let toastSeq = 0;
// action: optional { label, run } shown as a button (stays 8 s instead of 5).
export function toast(msg, kind = "info", action = null) {
  const id = ++toastSeq;
  toasts.push({ id, msg, kind, action });
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id);
    if (i !== -1) toasts.splice(i, 1);
  }, action ? 8000 : 5000);
}

// refreshing latches a poll in flight. The 5s interval fires regardless of
// whether the previous refresh returned, so on a slow tick (cold transcript
// cache, network-mounted home) the polls used to overlap and stack up, each
// redoing the same work the one before it had not finished.
let refreshing = false;

// Card badge counts. Piggybacks on the 5s refresh (no timer of its own) but
// each session is re-counted at most once per DOC_COUNT_TTL_MS, and at most
// DOC_COUNT_PER_TICK sessions per tick so many sessions never fan out at once.
// A failed count keeps the previous value. Never touches a model.
const DOC_COUNT_TTL_MS = 30000;
const DOC_COUNT_PER_TICK = 2;
const docCountAt = new Map();

function refreshDocCounts(ids) {
  const now = Date.now();
  for (const k of [...docCountAt.keys()]) if (!ids.includes(k)) docCountAt.delete(k);
  if (Object.keys(app.docChanged).some((k) => !ids.includes(k))) {
    app.docChanged = Object.fromEntries(Object.entries(app.docChanged).filter(([k]) => ids.includes(k)));
  }
  const due = ids
    .filter((id) => now - (docCountAt.get(id) ?? 0) >= DOC_COUNT_TTL_MS)
    .sort((a, b) => (docCountAt.get(a) ?? 0) - (docCountAt.get(b) ?? 0))
    .slice(0, DOC_COUNT_PER_TICK);
  for (const id of due) {
    docCountAt.set(id, now); // stamped on attempt: a failure is not retried every 5s
    listSessionDocs(id)
      .then((l) => {
        const n = (l?.entries ?? []).filter((e) => e.sinceStart).length;
        if (app.docChanged[id] !== n) app.docChanged = { ...app.docChanged, [id]: n };
      })
      .catch(() => {});
  }
}

export async function refresh() {
  if (refreshing) return;
  refreshing = true;
  // The outer finally is not decoration: a throw that escaped here would leave
  // the latch set and stop the app polling for the rest of the session.
  try {
    await refreshOnce();
  } finally {
    refreshing = false;
  }
}

async function refreshOnce() {
  try {
    app.sessions = await ListSessions();
    // Concurrent, not sequential. Each SessionStats is a separate bridge
    // crossing that blocks on a Go-side transcript read; awaiting them in a loop
    // made the tick cost the SUM rather than the max. Collecting first and
    // assigning once also means one reactive flush instead of N, so the sidebar
    // re-renders a single time per poll.
    const ids = app.sessions.map((s) => s.windowID);
    const stats = await Promise.all(ids.map((id) => SessionStats(id)));
    const next = {};
    ids.forEach((id, i) => { next[id] = stats[i]; });
    app.stats = next;
    refreshDocCounts(ids);
  } catch { /* plain browser / backend gone */ }
  try { app.companionState = await CompanionState(); } catch {}
  // The latch has no timer of its own; refresh() runs on a 5s poll (App.svelte)
  // and is what actually clears an expired error out of reactive state, so a
  // card's error tint does not stay lit forever once nothing else touches it.
  if (app.errorMs && Date.now() - app.errorMs >= ERROR_TTL_MS) app.errorMs = 0;
}

// preferredModel is config's default_model, falling back to the first entry.
// Not simply models[0]: new models merge in at the end of the catalog, so an
// upgraded config's first entry is whatever it happened to list first.
function preferredModel() {
  return (app.models.find((m) => m.default) ?? app.models[0]).id;
}

// reloadModels refreshes just the picker. Discovery runs in the background at
// launch, so this can land after the user has already opened the launch panel —
// it must not re-run the dependency preflight, and it must leave a selection the
// user has already made alone unless that model has gone away.
export async function reloadModels() {
  try { app.models = launchableModels(await Config()); } catch { return; }
  try { app.catalog = await Models(); } catch {}
  if (app.models.length && !app.models.some((m) => m.id === app.selectedModel)) {
    app.selectedModel = preferredModel();
  }
}

export async function loadAll() {
  // Computed once per process start, straight off the injectable pure
  // function — the day-rollover key it reads/writes lives entirely in
  // dayRollover.js, this call is the only place that touches it.
  try { app.firstRunOfDay = computeFirstRunOfDay(Date.now()); } catch {}
  try {
    app.models = launchableModels(await Config());
    if (app.models.length && !app.selectedModel) app.selectedModel = preferredModel();
  } catch {}
  try { app.keys = await KeyStatus(); } catch {}
  try { app.catalog = await Models(); } catch {}
  try { app.providers = await ListProviders(); } catch {}
  try { app.companionCfg = await GetCompanionConfig(); } catch {}
  if (app.companionCfg.kind === "panel") await companionLoadPack();
  // Event-first delivery from the four Go push points (finish, startup, launch,
  // kill); refresh() polls the binding as a fallback.
  try { EventsOn("companion:state", (st) => { app.companionState = st; }); } catch {}
  try {
    EventsOn("dash:session", (s) => {
      for (const [wid, st] of Object.entries(app.stats)) {
        if (st?.sessionID === s.id) {
          app.stats[wid] = { ...st, title: s.title, activity: s.state, tool: s.tool, target: s.target,
            summary: s.summary, activitySince: s.sinceMs, unread: s.unread };
        }
      }
    });
  } catch {}
  try {
    EventsOn("ledger:progress", (p) => {
      if (app.ledger.status) app.ledger.status = { ...app.ledger.status, progress: p };
    });
  } catch {}
  try {
    const focus = (f) => SetLiveFocus(f).catch(() => {});
    window.addEventListener("focus", () => focus(true));
    window.addEventListener("blur", () => focus(false));
    focus(document.hasFocus());
  } catch {}
  // Latch the most recent app:error. App.svelte already toasts the same event;
  // this is an independent subscription so App.svelte's delta stays at zero.
  try { EventsOn("app:error", () => { app.errorMs = Date.now(); }); } catch {}
  try { await migrateHistoryOnce(); } catch {}
  await checkDependencies();
  await refresh();
}


// ---- sidebar-companion actions ----
// Kind is enforced exclusive in Go at overlay-creation time; a frontend-only
// check would allow two pollers to exist during the transition.
export async function companionSetKind(kind) {
  try {
    await SetCompanionKind(kind);
    app.companionCfg.kind = kind;
    if (kind === "panel") await companionLoadPack();
  } catch (e) { toast("" + e, "error"); }
}

// The ONLY error case Go raises is "no pack configured"; every other problem
// arrives as a warning on the parsed pack. So a rejection here means "show the
// set-up affordance", not "something broke".
export async function companionLoadPack() {
  try {
    const p = await LoadCompanionPack();
    app.companionPack = p;
    app.companionWarnings = p?.warnings ?? [];
  } catch {
    app.companionPack = null;
    app.companionWarnings = [];
  }
}

export async function companionPickPack() {
  try {
    const name = await PickCompanionPack();
    if (!name) return;                       // cancelled
    app.companionCfg = await GetCompanionConfig();
    await companionLoadPack();
    toast("Companion pack: " + name);
  } catch (e) { toast("" + e, "error"); }
}

export async function companionClearPack() {
  try {
    await ClearCompanionPack();
    app.companionCfg.packPath = "";
    app.companionPack = null;
    app.companionWarnings = [];
  } catch (e) { toast("" + e, "error"); }
}

/** Re-read the saved config and the active pack after anything outside this
 *  file changed which pack is in use (the Settings grid, the generator's
 *  library, import, delete). Reloading only the pack left packPath stale. */
export async function companionRefresh() {
  try { app.companionCfg = await GetCompanionConfig(); } catch {}
  await companionLoadPack();
}

// checkDependencies snapshots the external tools and, by default, opens the
// preflight modal when a required one is missing. Running it at startup is the
// point: without it the first sign of a missing tmux is a failed launch
// reporting `exec: "tmux": executable file not found in %PATH%`, which tells a
// user nothing about what to install.
export async function checkDependencies({ openIfMissing = true } = {}) {
  try { app.deps = await DependencyStatus(); } catch { return; }
  if (openIfMissing && app.deps.some((t) => t.required && !t.found)) openDependencies();
}

export function openDependencies() {
  app.depsModal = { running: false, log: [], error: "", done: false };
}

export function closeDependencies() { app.depsModal = null; }

// runPwshInstall drives the on-demand PowerShell 7 download. Progress arrives as
// events; the subscriptions are dropped on the terminal one.
export async function runPwshInstall() {
  const s = app.depsModal;
  if (!s || s.running) return;
  s.running = true; s.error = ""; s.done = false; s.log = [];
  const offLog = EventsOn("pwsh-install:log", (line) => { s.log.push(line); });
  const offDone = EventsOn("pwsh-install:done", async () => {
    s.running = false; s.done = true; cleanup();
    // Re-snapshot rather than assume: the installer puts the managed copy on
    // PATH, so the row should now resolve to it.
    await checkDependencies({ openIfMissing: false });
    toast("PowerShell 7 installed — sessions ready", "info");
  });
  const offErr = EventsOn("pwsh-install:error", (msg) => {
    s.running = false; s.error = "" + msg; cleanup();
  });
  function cleanup() { offLog?.(); offDone?.(); offErr?.(); }
  try {
    await InstallPwsh();
  } catch (e) {
    s.running = false; s.error = "" + e; cleanup();
  }
}

// resumeID, when set, continues that Claude Code conversation (claude --resume)
// instead of starting a fresh one.
// profile/remember, when given, are this launch's choice (the confirm modal,
// the chat log) and leave the launch panel's own row untouched. skipCheck
// skips the routed-model pre-launch check (PreflightModal's "Launch anyway").
export async function launch(resumeID = "", { force = false, profile, remember, skipCheck = false } = {}) {
  if (typeof resumeID !== "string") resumeID = ""; // tolerate use as an event handler
  app.launchError = "";
  if (!app.folder.trim()) { app.launchError = "Pick a project folder first."; return; }
  // One launch at a time: a routed launch can wait seconds for the model proxy
  // to start, and a second click used to start a duplicate session.
  if (app.launching) { toast("Still starting " + baseName(app.launching.folder) + "…"); return; }
  // Owner decision 2026-12-04: a model Ollama didn't list at the last complete
  // Discover warns (Remove / Launch anyway / Cancel) instead of refusing. No
  // network call here; RetiredWarnModal re-enters with force.
  const detail = (app.catalog || []).find((x) => x.id === app.selectedModel);
  const warning = force ? null : retiredLaunchWarning(detail);
  if (warning) { app.retiredWarn = { warning, modelID: detail.id, resumeID, profile, remember }; return; }
  app.launching = { folder: app.folder, resume: !!resumeID, routed: !!detail?.routed || !!app.models.find((x) => x.id === app.selectedModel)?.routed };
  const pid = profile !== undefined ? profile : (app.selectedProfile || "");
  const rem = remember !== undefined ? !!remember : !!app.rememberProfile;
  try {
    const m = app.models.find((x) => x.id === app.selectedModel);
    const rc = !!(prefs.rcAutoEnable && m && !m.routed);
    const s = resumeID
      ? await ResumeSession(app.folder, app.selectedModel, resumeID, rc, pid, rem, skipCheck === true)
      : await LaunchSession(app.folder, app.selectedModel, rc, pid, rem, skipCheck === true);
    app.rememberProfile = false; // a per-launch choice: never carried to the next folder
    await refresh();
    app.sessionKey = s.windowID;
    if (s.warning) toast(s.warning, "warn");
  } catch (e) {
    const pf = parsePreflight(e);
    if (pf) { app.preflight = { ...pf, action: "launch", folder: app.folder, resumeID, profile: pid, remember: rem }; return; }
    const kind = localStartKind(e);
    if (kind) {
      const folder = app.folder, model = app.selectedModel;
      app.localStart = { kind, retry: () => { app.folder = folder; app.selectedModel = model; return launch(resumeID, { force: true, profile: pid, remember: rem, skipCheck }); } };
      return;
    }
    app.launchError = "" + e;
    maybeOfferLitellmInstall(e);
  } finally {
    app.launching = null;
  }
}

function baseName(p) {
  return (p || "").split("/").filter(Boolean).pop() || p;
}

// The pre-launch check blocked a launch or swap (PreflightModal). "Anyway"
// repeats exactly what was blocked with the check skipped.
export async function preflightAnyway() {
  const p = app.preflight;
  if (!p) return;
  app.preflight = null;
  if (p.action === "swap") return swapSession(p.windowID, p.modelID, true);
  app.folder = p.folder;
  app.selectedModel = p.modelID;
  return launch(p.resumeID || "", { force: true, profile: p.profile, remember: p.remember, skipCheck: true });
}
export function preflightOpenProviders() {
  app.preflight = null;
  app.drawer = "providers";
}
export function preflightCancel() {
  app.preflight = null;
}

// ---- LiteLLM first-run runtime installer ----
// Routed models (zen/bedrock) need the LiteLLM proxy, a Python package the DMG
// can't ship inline. When the backend reports it missing, offer to build an
// app-managed venv from an in-app button instead of sending the user to a shell.

function isLitellmMissing(e) {
  return ("" + e).toLowerCase().includes("litellm not found");
}

// maybeOfferLitellmInstall opens the installer when the error is the missing
// runtime; otherwise no-op so the normal error surface (toast/inline) stands.
export function maybeOfferLitellmInstall(e) {
  if (isLitellmMissing(e)) openLitellmInstaller();
}

export async function openLitellmInstaller() {
  let st = { python: "", canInstall: false };
  try { st = await LitellmRuntimeStatus(); } catch {}
  app.litellmInstall = {
    python: st.python, canInstall: st.canInstall,
    running: false, log: [], error: "", done: false,
  };
}

export function closeLitellmInstaller() { app.litellmInstall = null; }

export async function runLitellmInstall() {
  const s = app.litellmInstall;
  if (!s || s.running) return;
  s.running = true; s.error = ""; s.done = false; s.log = [];
  // Live progress arrives as events; unsubscribe on the terminal event.
  const offLog = EventsOn("litellm-install:log", (line) => { s.log.push(line); });
  const offDone = EventsOn("litellm-install:done", () => {
    s.running = false; s.done = true; cleanup();
    toast("LiteLLM runtime installed — routed models ready", "info");
  });
  const offErr = EventsOn("litellm-install:error", (msg) => {
    s.running = false; s.error = "" + msg; cleanup();
  });
  function cleanup() { offLog?.(); offDone?.(); offErr?.(); }
  try {
    await InstallLitellmRuntime();
  } catch (e) {
    s.running = false; s.error = "" + e; cleanup();
  }
}

// Launch-confirm modal: history surfaces call askLaunch to open it; the modal's
// Launch calls confirmLaunch (sets folder+model, closes modal+drawer, launches);
// Cancel calls cancelLaunch.
//
// The box also offers to resume the folder's newest conversation: `last` is
// undefined while it is looked up, null when there is none, else its ChatInfo.
export function askLaunch(folder, modelID, missing = false) {
  app.launchConfirm = { folder, modelID, missing, last: undefined };
  // Through a promise: a missing binding (plain browser) throws synchronously.
  Promise.resolve().then(() => LastChat(folder))
    .then((info) => info?.id ? info : null, () => null)
    .then((last) => { if (app.launchConfirm?.folder === folder) app.launchConfirm.last = last; });
}
export async function confirmLaunch(folder, modelID, resumeID = "", opts = {}) {
  // Refuse before touching anything, so the dialog (and the user's choice)
  // stays put while another launch is still starting.
  if (app.launching) { toast("Still starting " + baseName(app.launching.folder) + "…"); return; }
  app.folder = folder;
  if (modelID) app.selectedModel = modelID;

  app.launchConfirm = null;
  app.chatLog = null;
  app.drawer = null;
  await launch(resumeID, { profile: opts.profile, remember: opts.remember });
}
export function cancelLaunch() {
  app.launchConfirm = null;
}

// Chat log: the readable transcript of a conversation, shown over the launch
// box. The terminal cannot lay out right-to-left text; this view can.
let chatSeq = 0;
export async function openChatLog(folder, info, modelID, missing = false) {
  const seq = ++chatSeq; // $state proxies break identity checks; a counter does not
  app.chatLog = { seq, folder, info, modelID, missing, msgs: null, error: "" };
  try {
    const msgs = await ChatLog(folder, info.id);
    if (app.chatLog?.seq === seq) app.chatLog.msgs = msgs ?? [];
  } catch (e) {
    if (app.chatLog?.seq === seq) app.chatLog.error = "" + e;
  }
}
export function closeChatLog() { app.chatLog = null; }

// About panel: build info comes from Go (defaults to dev values in a plain
// browser); openURL hands links to the OS browser, never the app webview.
export async function buildInfo() {
  try { return await GetBuildInfo(); }
  catch { return { version: "dev", commit: "", buildDate: "" }; }
}
export function openURL(url) {
  try { BrowserOpenURL(url); } catch { /* no runtime in a plain browser */ }
}

export async function pickFolder() {
  try {
    const p = await PickFolder();
    if (p) app.folder = p;
  } catch (e) { app.launchError = "" + e; }
}

export async function select(windowID) {
  try {
    await SelectSession(windowID);
    app.finished[windowID] = false;
    app.sessionKey = windowID + ":" + Date.now(); // force pane reconnect
    app.view = "terminal";
    await refresh();
  } catch (e) { toast("" + e, "error"); }
}

export async function killSession(windowID) {
  try {
    await KillSession(windowID);
    delete app.stats[windowID];
    forget(windowID);
    if (app.sessionKey.split(":")[0] === windowID) { app.sessionKey = ""; app.view = "home"; }
    await refresh();
  } catch (e) { toast("" + e, "error"); }
}

export async function renameSession(windowID, name) {
  try {
    if (name.trim()) await RenameSession(windowID, name.trim());
    await refresh();
  } catch (e) { toast("" + e, "error"); }
}

export async function swapSession(windowID, modelID, skipCheck = false) {
  // RC survives native→native swaps (backend re-enables it); routed targets
  // can't bridge, so warn when the swap silently drops an active handoff.
  const hadRC = !!app.stats[windowID]?.remoteControl;
  const targetRouted = !!app.models.find((m) => m.id === modelID)?.routed;
  try {
    const s = await SwapModel(windowID, modelID, skipCheck === true);
    app.sessionKey = s.windowID + ":" + Date.now();
    await refresh();
    if (hadRC && targetRouted) {
      toast(`Swapped to ${modelID} — remote control dropped (routed sessions can't bridge)`);
    } else {
      toast(`Swapped to ${modelID}`);
    }
    if (s.warning) toast(s.warning, "warn");
  } catch (e) {
    const pf = parsePreflight(e);
    if (pf) { app.preflight = { ...pf, action: "swap", windowID }; return; }
    const kind = localStartKind(e);
    if (kind) { app.localStart = { kind, retry: () => swapSession(windowID, modelID, skipCheck) }; return; }
    toast("" + e, "error"); maybeOfferLitellmInstall(e);
  }
}

// ---- config actions (drawers own their pending-input state; these throw so
// the drawer can render the error inline at the failing control) ----
export async function saveKey(env, value) {
  await SetKey(env, value.trim());
  app.keys = await KeyStatus();
  app.models = launchableModels(await Config());
  app.providers = await ListProviders();
}
export async function clearKey(env) {
  await ClearKey(env);
  app.keys = await KeyStatus();
  app.models = launchableModels(await Config());
  app.providers = await ListProviders();
}
export function providerLabel(type) {
  return { "opencode-go": "OpenCode Zen/Go", bedrock: "AWS Bedrock", "ollama-cloud": "Ollama Cloud", "ollama-local": "Ollama · this Mac" }[type] ?? type;
}
export async function addProvider(type, apiBase = "", region = "") {
  await AddProvider(type, apiBase, region);
  app.providers = await ListProviders();
  app.keys = await KeyStatus();
}
export async function removeProvider(type) {
  await RemoveProvider(type);
  app.providers = await ListProviders();
  app.keys = await KeyStatus();
  app.catalog = await Models();
  app.models = launchableModels(await Config());
}
export async function discoverZen() {
  return await DiscoverZenModels();
}
export async function discoverOllama() {
  const found = await DiscoverOllamaModels();
  // Discover also merged limits, capabilities and retired flags into the
  // catalog on the Go side; reload so the drawer and launch() see them.
  await reloadModels();
  return found;
}
export async function addModel(model) {
  await AddModel(model);
  app.catalog = await Models();
  app.models = launchableModels(await Config());
  app.keys = await KeyStatus();
}
export async function removeModel(id) {
  await RemoveModel(id);
  app.catalog = await Models();
  app.models = launchableModels(await Config());
  app.keys = await KeyStatus();
}
export async function setModelAutoContinue(id, on) {
  await SetModelAutoContinue(id, on);
  app.catalog = await Models();
}
// scope: "geo" (default — US profiles for a us-* region) or "global".
export async function discoverBedrock(region, scope = "geo") {
  return await DiscoverBedrockModels(region, scope);
}
// refreshNativeModels re-checks Anthropic for models newer than this build.
// Throws so the drawer can render the reason inline — a missing or expired
// Claude Code login is the common failure, and it is one the user can fix.
export async function refreshNativeModels() {
  await RefreshModels();
  // Reload here rather than waiting on the models:updated event the backend
  // also emits. That event exists for the passes nobody asked for (launch, the
  // daily ticker); a button the user just pressed should show its own result
  // directly, not depend on an event round-trip landing.
  await reloadModels();
}
export async function fetchPlanUsage() {
  return await PlanUsage(); // throws -> drawer renders the error inline
}

export async function enableRemoteControl(windowID) {
  try {
    await EnableRemoteControl(windowID);
    toast("Remote control on — QR code in the terminal");
    await select(windowID); // put the QR on screen
  } catch (e) { toast("" + e, "error"); }
}

export function markFinished(windowID) {
  app.finished[windowID] = true;
  const s = app.sessions.find((x) => x.windowID === windowID);
  toast(`${s?.name ?? windowID} finished`);
  SessionStats(windowID).then((st) => { app.stats[windowID] = st; }).catch(() => {});
}

export async function refreshLedger() {
  try { app.ledger.status = await LedgerStatus(); } catch {}
  try { app.ledger.projects = (await DashSnapshot()).projects; } catch {}
}
export async function setLedger(on, titles) {
  try { app.ledger.status = await SetLedgerConsent(on, titles); } catch (e) { app.launchError = String(e); }
  await refreshLedger();
}
export async function setLedgerExcluded(paths) { try { await SetLedgerExcluded(paths); } catch {} await refreshLedger(); }
export async function forgetProject(key) { try { await ForgetProject(key); } catch {} await refreshLedger(); }
export async function deleteLedger() { try { await DeleteLedger(); } catch {} await refreshLedger(); }

export const SETTINGS_TABS = ["look", "terminal", "sessions", "companion", "raid"];

// openSettings opens the Settings drawer, on `tab` when given, else on the
// tab last used this run.
export function openSettings(tab) {
  if (SETTINGS_TABS.includes(tab)) app.settingsTab = tab;
  app.drawer = "settings";
}

// ---- Capability profiles (phase C) ----
// Through a promise everywhere: a missing binding (plain browser) throws
// synchronously.
export async function loadProfiles() {
  try {
    const list = await Promise.resolve().then(() => ListProfiles());
    if (Array.isArray(list)) app.profiles = list;
  } catch { /* no binding (plain browser): keep what we have */ }
  return app.profiles;
}
export async function launchProfileFor(folder, resume) {
  try { return (await Promise.resolve().then(() => LaunchProfile(folder, resume))) || ""; } catch { return ""; }
}
export async function profileSummary(profileID, modelID) {
  try { return (await Promise.resolve().then(() => ProfileSummary(profileID, modelID))) || { lines: [], mismatch: "", native: false }; }
  catch { return { lines: [], mismatch: "", native: false }; }
}
export function profileName(id) {
  return app.profiles.find((v) => v.profile.id === id)?.profile.name || id;
}
// A helper failing mid-session (spec §6.2 "never silent"): one toast per
// session and message, even if the event arrives again.
const noticesSeen = new Set();
export function capabilityNotice(n) {
  const key = (n?.tag || "") + "|" + (n?.message || "");
  if (!n?.message || noticesSeen.has(key)) return;
  noticesSeen.add(key);
  toast(`${n.session || "A session"}: ${n.message}`, "info");
}

// Capabilities drawer actions. Each reloads the list; errors are thrown so the
// editor can show them inline.
export async function loadHelperStatus() {
  try { return (await Promise.resolve().then(() => HelperStatus())) || []; } catch { return []; }
}
export function openProfileEditor(profile, { builtIn = false, folders = [] } = {}) {
  app.profileEdit = { profile: JSON.parse(JSON.stringify(profile)), builtIn, folders };
  app.drawer = "profile-editor";
}
export function closeProfileEditor() {
  app.profileEdit = null;
  app.drawer = "capabilities";
}
export async function saveProfileAction(p) {
  await SaveProfile(p);
  await loadProfiles();
  closeProfileEditor();
}
export async function deleteProfileAction(id) {
  await DeleteProfile(id);
  await loadProfiles();
  closeProfileEditor();
}
export async function setDefaultProfileAction(id) {
  try { await SetDefaultProfile(id); } catch (e) { toast("" + e, "error"); return; }
  await loadProfiles();
}
