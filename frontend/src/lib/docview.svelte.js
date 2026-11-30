// Docs library state. Deliberately decision-free: $state is a compiler rune,
// so a .svelte.js file cannot be reached by `node --test` — everything that
// DECIDES lives in docs.js.
import { app } from "./stores.svelte.js";

export const lib = $state({
  root: "", windowID: "", tab: "recent", query: "", sel: "",
  layout: "drawer", helperOpen: true,
  // Set by openDoc: once the listing lands, DocsLibrary leaves "This session"
  // for "Recent" if the session tab does not list the selected doc.
  reveal: false,
});

function show() { app.drawer = "docs"; }

export function openDocsList(root, windowID, sinceOnly) {
  const same = lib.root === root;
  lib.windowID = windowID ?? "";
  lib.tab = lib.windowID && sinceOnly ? "session" : "recent";
  if (!same) { lib.sel = ""; lib.query = ""; }
  lib.root = root;
  lib.reveal = false;
  show();
}

export function openDoc(root, rel) {
  if (lib.root !== root) { lib.tab = "recent"; lib.query = ""; lib.windowID = ""; }
  lib.root = root;
  lib.query = ""; // a leftover search must not hide the row being selected
  lib.sel = rel;
  lib.reveal = true;
  show();
}

export function openLibrary(root, tab = "recent") {
  lib.windowID = ""; // project-wide entry: never keep a session card's listing
  if (lib.root !== root) { lib.sel = ""; lib.query = ""; }
  lib.root = root;
  lib.tab = tab;
  lib.reveal = false;
  show();
}

export function closeLibrary() {
  if (app.drawer === "docs") app.drawer = null;
}

export function toggleLayout() {
  lib.layout = lib.layout === "drawer" ? "main" : "drawer";
}
