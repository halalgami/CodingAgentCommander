<script>
  // Terminal font-size shortcuts ⌘= / ⌘- / ⌘0, and dashboard ⌘D / ⌘1–⌘7. Window-level CAPTURE listener
  // (like ⌘K) so it works while xterm has focus. Matches ONLY these three
  // combos (plus ⌘⇧R / ⌘⇧O) — ESC stays element-scoped per the focus-scoping rule.
  import { prefs, setPref } from "../prefs.svelte.js";
  import { toast } from "../stores.svelte.js";
  import { toggleHome, setMode } from "../dashboard/dash.svelte.js";
  import { app } from "../stores.svelte.js";
  import { togglePanel } from "../rooms/rooms.svelte.js";
  import { openLibrary, closeLibrary, toggleList, toggleHelper } from "../docview.svelte.js";
  import { listProjects } from "../history.js";
  import { pickDocRoot } from "../docs.js";

  // ⌘⇧O: toggle the Documents library on the current project's Recent tab.
  function toggleLibrary() {
    if (app.drawer === "docs") { closeLibrary(); return; }
    const cwd = app.stats[app.sessionKey.split(":")[0]]?.cwd ?? "";
    if (cwd) { openLibrary(cwd, "recent"); return; }
    listProjects().then((p) => { const r = pickDocRoot("", p); if (r) openLibrary(r, "recent"); }).catch(() => {});
  }

  function onkey(e) {
    // Documents drawer: ⌘\ toggles the list (matched on the key's position,
    // because on many layouts "\" needs Option), ⌘⇧H the helper.
    if (e.metaKey && !e.ctrlKey && app.drawer === "docs") {
      if (e.code === "Backslash" || (e.key === "\\" && !e.altKey)) { e.preventDefault(); e.stopPropagation(); toggleList(); return; }
      if (e.shiftKey && !e.altKey && (e.key === "h" || e.key === "H")) { e.preventDefault(); e.stopPropagation(); toggleHelper(); return; }
    }
    if (!e.metaKey || e.altKey || e.ctrlKey) return;
    // ⌘⇧R: the room panel for the selected session's project (rooms UX §13).
    if (e.shiftKey && (e.key === "r" || e.key === "R")) { e.preventDefault(); e.stopPropagation(); togglePanel(app.stats[app.sessionKey.split(":")[0]]?.cwd); return; }
    if (e.shiftKey && (e.key === "o" || e.key === "O")) { e.preventDefault(); e.stopPropagation(); toggleLibrary(); return; }
    if (e.key === "d" || e.key === "D") { e.preventDefault(); e.stopPropagation(); toggleHome(); return; }
    const mode = { "1": "triage", "2": "river", "3": "city", "4": "raid", "5": "fleet", "6": "cic", "7": "sector", "8": "asturlab" }[e.key];
    if (mode) { e.preventDefault(); e.stopPropagation(); setMode(mode); return; }
    let next = null;
    if (e.key === "=" || e.key === "+") next = Math.min(prefs.fontSize + 1, 20);
    else if (e.key === "-") next = Math.max(prefs.fontSize - 1, 11);
    else if (e.key === "0") next = 13;
    if (next === null || next === prefs.fontSize) { if (next !== null) e.preventDefault(); return; }
    e.preventDefault();
    e.stopPropagation();
    setPref("fontSize", next);
    toast(`Terminal font ${next}px`);
  }
  $effect(() => {
    window.addEventListener("keydown", onkey, true);
    return () => window.removeEventListener("keydown", onkey, true);
  });
</script>
