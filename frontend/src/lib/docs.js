// Pure logic for the doc viewer.
//
// This file imports NOTHING on purpose. It is exercised by `node --test`, and
// the generated Wails bindings are ESM whose named exports resolve at link
// time — importing them here would break every test in this file. The binding
// wrappers live in projectdocs.js. Rendering lives in Go (spec R2.2), so there
// is no renderer here at all.

// The iframe sandbox for rendered documents: the empty, maximally restrictive
// value. No allow-scripts, so nothing in a document executes; no
// allow-same-origin, so the frame keeps an opaque origin with no path to the
// parent window where this app's Go bindings live.
export const DOC_SANDBOX = "";

const DOC_CSS = `
  :root { color-scheme: dark; }
  body {
    margin: 0; padding: 16px 18px 48px;
    background: var(--doc-bg, #14161a); color: var(--doc-fg, #e6e6e6);
    font: 14px/1.65 -apple-system, "Segoe UI", system-ui, sans-serif;
    word-wrap: break-word;
  }
  h1, h2, h3, h4 { line-height: 1.25; margin: 1.4em 0 0.6em; }
  h1 { font-size: 1.5em; } h2 { font-size: 1.25em; } h3 { font-size: 1.1em; }
  h1, h2 { border-bottom: 1px solid var(--doc-border, #2a2e35); padding-bottom: 0.3em; }
  code, pre { font-family: ui-monospace, "JetBrains Mono", monospace; font-size: 0.9em; }
  code { background: var(--doc-code, #1d2026); padding: 0.15em 0.35em; border-radius: 3px; }
  pre { background: var(--doc-code, #1d2026); padding: 12px; border-radius: 6px; overflow-x: auto; }
  pre code { background: none; padding: 0; }
  blockquote { margin: 1em 0; padding: 0 1em; border-left: 3px solid var(--doc-border, #2a2e35); color: var(--doc-dim, #a9b0ba); }
  table { border-collapse: collapse; display: block; overflow-x: auto; }
  th, td { border: 1px solid var(--doc-border, #2a2e35); padding: 6px 10px; }
  hr { border: 0; border-top: 1px solid var(--doc-border, #2a2e35); }
  input[type="checkbox"] { margin-right: 6px; }
  /* Go keeps the anchor element and drops every href, so these are visible but
     inert: underlined to show something WAS linked, in the accent colour when
     the theme supplies one (else the body colour) and with a default cursor so they do not invite a click that cannot happen.
     The drawer's link list is where the targets actually live. */
  a { color: var(--doc-accent, inherit); text-decoration: underline dotted; text-underline-offset: 2px; cursor: default; }
  .chroma { background: none; }
`;

// docSrcdoc wraps Go's sanitized HTML in the document that goes into srcdoc.
// The CSP is layer two: no network of any kind, so no remote image can act as
// a read receipt and no script has a source to load from. extraCSS is the
// highlighting stylesheet Go generated from a static theme.
export function docSrcdoc(bodyHTML, extraCSS, vars) {
  const v = vars ?? {};
  const names = ["bg", "fg", "dim", "border", "code", "accent"];
  const safe = /^[#a-z0-9(),.%\s\/-]+$/i;
  const decl = names.filter((k) => typeof v[k] === "string" && safe.test(v[k])).map((k) => `--doc-${k}: ${v[k]};`).join(" ");
  const root = decl ? `:root { ${decl} }` : "";
  return '<!doctype html><html><head><meta charset="utf-8">' +
    '<meta http-equiv="Content-Security-Policy" ' +
    `content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">` +
    `<style>${root}${DOC_CSS}${extraCSS ?? ""}</style></head><body>${bodyHTML}</body></html>`;
}

// showContents: the contents toggle is offered from three headings up.
export function showContents(headings) {
  return Array.isArray(headings) && headings.length >= 3;
}

// The exact shape Go's contentsHTML builds: "#h-n" targets only, escaped text.
// Anything else is refused here too, so the base below can never be paired
// with an href Go didn't write.
const CONTENTS_SHAPE = /^<nav class="doc-contents" aria-label="Contents"><ol>(<li class="l[1-3]"><a href="#h-[0-9]{1,5}">[^<>"]*<\/a><\/li>)+<\/ol><\/nav>$/;

const CONTENTS_CSS = `
  body { max-width: none; margin: 0; padding: 0; }
  nav.doc-contents {
    position: fixed; top: 0; left: 0; bottom: 0; width: 240px; overflow-y: auto;
    padding: 14px 12px; border-right: 1px solid var(--doc-border, #2a2e35);
    background: var(--doc-bg, #14161a); font-size: 13px; line-height: 1.45; box-sizing: border-box;
  }
  nav.doc-contents ol { list-style: none; margin: 0; padding: 0; }
  nav.doc-contents li { margin: 0 0 6px; }
  nav.doc-contents li.l2 { padding-left: 12px; } nav.doc-contents li.l3 { padding-left: 24px; }
  nav.doc-contents a { color: var(--doc-dim, #a9b0ba); text-decoration: none; cursor: pointer; }
  nav.doc-contents a:hover { color: var(--doc-fg, #e6e6e6); }
  main.doc-main { margin-left: 240px; padding: 16px 18px 48px; }
  main.doc-main > * { max-width: 72ch; margin-left: auto; margin-right: auto; }
`;

// docContentsSrcdoc is docSrcdoc with Go's contents nav inside the frame.
// The jump is a same-document "#h-n" link, which stays in the document only
// under <base href="about:srcdoc"> -- without it the srcdoc inherits the app's
// base URL and the link navigates the frame away (Phase D Task 1, D-E11,
// guarded by tests/doc-jump.spec.js). A nav of any other shape gets neither.
export function docContentsSrcdoc(bodyHTML, extraCSS, vars, nav) {
  if (typeof nav !== "string" || !CONTENTS_SHAPE.test(nav)) return docSrcdoc(bodyHTML, extraCSS, vars);
  const out = docSrcdoc(`${nav}<main class="doc-main">${bodyHTML}</main>`, (extraCSS ?? "") + CONTENTS_CSS, vars);
  return out.replace("<head>", '<head><base href="about:srcdoc">');
}

// pickDocRoot chooses the one project whose documents are listed: the selected
// session's cwd, else the most recently opened project. Go sorts ListProjects
// pinned-first, so "newest" is computed here rather than taken from entry zero.
export function pickDocRoot(sessionCwd, projects) {
  if (sessionCwd) return sessionCwd;
  const rows = Array.isArray(projects) ? projects : [];
  let best = null;
  for (const p of rows) {
    if (!p || !p.folder) continue;
    if (!best || (p.lastOpened ?? 0) > (best.lastOpened ?? 0)) best = p;
  }
  return best ? best.folder : "";
}

// Deliberately uncapped: the palette renders only its top 12 after fuzzy
// matching, and capping here would make a document unsearchable rather than
// merely unrendered.
export function docPaletteItems(listing, nowSeconds) {
  const entries = listing && Array.isArray(listing.entries) ? listing.entries : [];
  return entries.map((e) => ({
    rel: e.rel,
    label: `Doc: ${e.rel}`,
    hint: relDocTime(e.modTime, nowSeconds),
  }));
}

export function relDocTime(unixSeconds, nowSeconds) {
  if (!unixSeconds) return "";
  const s = Math.max(0, Math.round(nowSeconds - unixSeconds));
  if (s < 60) return "just now";
  const m = Math.round(s / 60); if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60); if (h < 24) return `${h}h ago`;
  return `${Math.round(h / 24)}d ago`;
}

// joinDocPath builds a display/clipboard path in the separator the root
// already uses. Rel always arrives forward-slashed from Go.
export function joinDocPath(root, rel) {
  const r = String(root ?? "");
  const sep = r.includes("\\") && !r.includes("/") ? "\\" : "/";
  const base = r.replace(/[\\/]+$/, "");
  const tail = String(rel ?? "").split("/").join(sep);
  return base ? base + sep + tail : tail;
}

// classifyDocLink decides what a link found in a document can do. The default
// is "inert": a scheme not named here does nothing at all. "doc" means the
// viewer can open it, which under spec R2.3 is any text file — the Go guard
// re-validates and the binary sniff refuses what is not text.
export function classifyDocLink(href) {
  const h = typeof href === "string" ? href.trim() : "";
  if (!h) return "inert";
  if (/^https?:\/\//i.test(h)) return "external";
  if (/^[a-z][a-z0-9+.-]*:/i.test(h)) return "inert"; // javascript:, data:, file:, mailto:
  if (h.startsWith("#")) return "inert";
  return "doc";
}

// resolveDocRel resolves a relative link against the document containing it,
// returning a root-relative path or null. Null is a refusal; what it does
// return is still re-validated by the Go guard.
export function resolveDocRel(fromRel, href) {
  if (classifyDocLink(href) !== "doc") return null;
  const target = href.trim().split("#")[0].split("?")[0];
  if (!target || target.startsWith("/")) return null;
  const base = String(fromRel || "").split("/").slice(0, -1);
  const out = [];
  for (const seg of [...base, ...target.split("/")]) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") {
      if (!out.length) return null; // climbs out of the project
      out.pop();
      continue;
    }
    out.push(seg);
  }
  return out.length ? out.join("/") : null;
}

// Library groups, in display order. The type strings come from Go's DocEntry.type.
export const DOC_TYPE_GROUPS = [
  ["spec", "Specs"], ["plan", "Plans"], ["state", "Project state"],
  ["agent", "Agent instructions"], ["guide", "Guides"], ["data", "Data & config"],
  ["other", "Other"],
];

export function groupDocs(entries) {
  const rows = Array.isArray(entries) ? entries : [];
  const out = [];
  for (const [type, label] of DOC_TYPE_GROUPS) {
    const es = rows.filter((e) => e.type === type);
    if (es.length) out.push({ type, label, entries: es });
  }
  return out;
}

// pinned follows pin order; recent is everything else in the given (newest
// first) order. Pins naming a doc no longer listed are skipped.
export function recentDocs(entries, pinnedRels) {
  const rows = Array.isArray(entries) ? entries : [];
  const byRel = new Map(rows.map((e) => [e.rel, e]));
  const pinned = [];
  const seen = new Set();
  for (const r of pinnedRels ?? []) {
    const e = byRel.get(r);
    if (e && !seen.has(r)) { pinned.push(e); seen.add(r); }
  }
  return { pinned, recent: rows.filter((e) => !seen.has(e.rel)) };
}

// Whether the "This session" tab lists rel: the entries Go flagged
// sinceStart, or every entry when none are (DocList's fallback-to-all).
export function sessionTabLists(entries, rel) {
  const rows = Array.isArray(entries) ? entries : [];
  const since = rows.filter((e) => e.sinceStart);
  return (since.length ? since : rows).some((e) => e.rel === rel);
}

export function togglePin(pinsByRoot, root, rel) {
  const cur = (pinsByRoot ?? {})[root] ?? [];
  const next = cur.includes(rel) ? cur.filter((r) => r !== rel) : [...cur, rel];
  return { ...pinsByRoot, [root]: next };
}

function idVersion(id) {
  // Date stamps (6+ digit runs, e.g. -20241022) are not versions.
  return (String(id).replace(/\d{6,}/g, "").match(/\d+/g) ?? []).map(Number);
}
function cmpVersion(a, b) {
  const n = Math.max(a.length, b.length);
  for (let i = 0; i < n; i++) {
    const d = (a[i] ?? 0) - (b[i] ?? 0);
    if (d) return d;
  }
  return 0;
}

// Helper model chain: saved, else newest native haiku, else first native,
// else first model, else nothing. models is the app.catalog shape.
export function pickHelperModel(models, savedId) {
  const ms = Array.isArray(models) ? models : [];
  if (savedId && ms.some((m) => m.id === savedId)) return { id: savedId, note: "" };
  const note = savedId ? "Saved model no longer configured" : "";
  const native = ms.filter((m) => !m.routed);
  let best = null;
  for (const m of native) {
    if (!String(m.id).includes("haiku")) continue;
    if (!best || cmpVersion(idVersion(m.id), idVersion(best.id)) > 0) best = m;
  }
  const pick = best ?? native[0] ?? ms[0];
  if (!pick) return { id: "", note: "Add a model in Settings" };
  return { id: pick.id, note };
}

export function helperProviders(models) {
  return [...new Set((Array.isArray(models) ? models : []).map((m) => m.provider))];
}

export function helperModelsFor(models, provider) {
  return (Array.isArray(models) ? models : []).filter((m) => m.provider === provider);
}
