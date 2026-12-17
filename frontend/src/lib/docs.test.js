import { test } from "node:test";
import assert from "node:assert/strict";
import {
  DOC_SANDBOX, docSrcdoc, pickDocRoot, docPaletteItems, relDocTime,
  joinDocPath, classifyDocLink, resolveDocRel, sessionTabLists,
  showContents, docContentsSrcdoc,
} from "./docs.js";

// The tripwire for the whole design. Rendered markdown comes from cloned
// repositories, and this app's Go bindings live on `window` in the parent.
// allow-scripts alone collapses the layering; allow-scripts TOGETHER WITH
// allow-same-origin hands a document the bindings outright.
test("the viewer sandbox grants nothing", () => {
  assert.equal(DOC_SANDBOX, "");
  assert.ok(!DOC_SANDBOX.includes("allow-scripts"));
  assert.ok(!DOC_SANDBOX.includes("allow-same-origin"));
});

test("the frame carries a no-network CSP and no script source", () => {
  const html = docSrcdoc("<h1>hi</h1>", ".chroma { color: red }");
  assert.ok(html.includes("default-src 'none'"));
  assert.ok(html.includes("img-src data:"));
  assert.ok(html.includes("style-src 'unsafe-inline'"));
  assert.ok(!/<script/i.test(html));
  assert.ok(html.includes("<h1>hi</h1>"));
  assert.ok(html.includes(".chroma { color: red }")); // Go's highlighting CSS
});

test("the root is the selected session's cwd when there is one", () => {
  assert.equal(pickDocRoot("/p/session", [{ folder: "/p/newer", lastOpened: 20 }]), "/p/session");
});

// Go sorts ListProjects pinned-first, so "newest" cannot be entry zero.
test("with no session, the root is the newest project, pinning ignored", () => {
  const projects = [
    { folder: "/p/pinned-old", lastOpened: 5, pinned: true },
    { folder: "/p/newest", lastOpened: 30, pinned: false },
    { folder: "/p/middle", lastOpened: 10, pinned: false },
  ];
  assert.equal(pickDocRoot("", projects), "/p/newest");
  assert.equal(pickDocRoot("", []), "");
  assert.equal(pickDocRoot(null, null), "");
});

test("palette items follow the label convention and carry a relative time", () => {
  const now = 1_000_000;
  const items = docPaletteItems({
    entries: [
      { rel: "docs/PROJECT_STATE.md", modTime: now - 120, size: 10 },
      { rel: "notes.json", modTime: now - 7200, size: 10 },
    ],
    truncated: false,
  }, now);
  assert.equal(items[0].label, "Doc: docs/PROJECT_STATE.md");
  assert.equal(items[0].rel, "docs/PROJECT_STATE.md");
  assert.equal(items[0].hint, "2m ago");
  assert.equal(items[1].hint, "2h ago");
});

// Every document must stay FINDABLE: the palette's own slice(0, 12) bounds what
// is rendered, so capping here would make document 51 unsearchable — the
// opposite of what a fuzzy palette is for.
test("palette items are not capped before fuzzy matching", () => {
  const entries = Array.from({ length: 800 }, (_, i) => ({ rel: `d${i}.md`, modTime: 1, size: 1 }));
  assert.equal(docPaletteItems({ entries, truncated: true }, 10).length, 800);
  assert.equal(docPaletteItems(null, 10).length, 0);
  assert.equal(docPaletteItems({ entries: [] }, 10).length, 0);
});

test("relDocTime reads as recency, not as a timestamp", () => {
  assert.equal(relDocTime(1000, 1010), "just now");
  assert.equal(relDocTime(1000, 1000 + 120), "2m ago");
  assert.equal(relDocTime(1000, 1000 + 7200), "2h ago");
  assert.equal(relDocTime(1000, 1000 + 172800), "2d ago");
  assert.equal(relDocTime(0, 5000), "");
});

// Copy path must produce a path the OS accepts. A Windows root joined with a
// forward-slashed rel is not one.
test("joinDocPath uses the separator the root already uses", () => {
  assert.equal(joinDocPath("/Users/me/proj", "docs/a.md"), "/Users/me/proj/docs/a.md");
  assert.equal(joinDocPath("/Users/me/proj/", "docs/a.md"), "/Users/me/proj/docs/a.md");
  assert.equal(joinDocPath("C:\\Users\\me\\proj", "docs/a.md"), "C:\\Users\\me\\proj\\docs\\a.md");
  assert.equal(joinDocPath("", "a.md"), "a.md");
});

// Go returns hrefs verbatim, including a javascript: one, so the classifier is
// what makes such a link inert — and it is tested here rather than trusted.
test("links are classified, and anything unrecognised is inert", () => {
  assert.equal(classifyDocLink("https://example.com"), "external");
  assert.equal(classifyDocLink("http://example.com"), "external");
  assert.equal(classifyDocLink("./notes.md"), "doc");
  assert.equal(classifyDocLink("../docs/spec.markdown"), "doc");
  assert.equal(classifyDocLink("./main.go"), "doc");     // reading scope is any text file
  assert.equal(classifyDocLink("javascript:alert(1)"), "inert");
  assert.equal(classifyDocLink("JaVaScRiPt:alert(1)"), "inert");
  assert.equal(classifyDocLink("data:text/html,<x>"), "inert");
  assert.equal(classifyDocLink("file:///etc/passwd"), "inert");
  assert.equal(classifyDocLink("mailto:a@b.c"), "inert");
  assert.equal(classifyDocLink("#section"), "inert");
  assert.equal(classifyDocLink(""), "inert");
  assert.equal(classifyDocLink(null), "inert");
});

test("relative links resolve against the containing document", () => {
  assert.equal(resolveDocRel("docs/plans/a.md", "./b.md"), "docs/plans/b.md");
  assert.equal(resolveDocRel("docs/plans/a.md", "../specs/c.md"), "docs/specs/c.md");
  assert.equal(resolveDocRel("a.md", "sub/d.markdown"), "sub/d.markdown");
  assert.equal(resolveDocRel("docs/a.md", "b.md#heading"), "docs/b.md");
  assert.equal(resolveDocRel("docs/a.md", "b.md?v=1"), "docs/b.md");
  assert.equal(resolveDocRel("docs/a.md", "../../escape.md"), null);
  assert.equal(resolveDocRel("a.md", "/abs.md"), null);
  assert.equal(resolveDocRel("a.md", "https://example.com/x.md"), null);
});

import {
  groupDocs, recentDocs, togglePin, pickHelperModel, helperProviders, helperModelsFor,
} from "./docs.js";

test("groupDocs orders by table and drops empty groups", () => {
  const e = [
    { rel: "a", type: "guide" }, { rel: "b", type: "spec" },
    { rel: "c", type: "guide" }, { rel: "d", type: "plan" },
  ];
  const g = groupDocs(e);
  assert.deepEqual(g.map((x) => x.type), ["spec", "plan", "guide"]);
  assert.deepEqual(g.map((x) => x.label), ["Specs", "Plans", "Guides"]);
  assert.deepEqual(g[2].entries.map((x) => x.rel), ["a", "c"]);
});

test("recentDocs puts pins first and skips missing", () => {
  const e = [{ rel: "a" }, { rel: "b" }, { rel: "c" }];
  const r = recentDocs(e, ["c", "gone", "a"]);
  assert.deepEqual(r.pinned.map((x) => x.rel), ["c", "a"]);
  assert.deepEqual(r.recent.map((x) => x.rel), ["b"]);
});

test("togglePin adds then removes without mutating", () => {
  const p0 = { "/r": ["x"] };
  const p1 = togglePin(p0, "/r", "y");
  assert.deepEqual(p1, { "/r": ["x", "y"] });
  assert.deepEqual(p0, { "/r": ["x"] });
  const p2 = togglePin(p1, "/r", "x");
  assert.deepEqual(p2, { "/r": ["y"] });
  assert.deepEqual(togglePin({}, "/q", "z"), { "/q": ["z"] });
});

const M = (id, provider = "anthropic", routed = false) => ({ id, label: id, provider, routed });

test("pickHelperModel prefers saved", () => {
  const ms = [M("claude-haiku-4-5"), M("other")];
  assert.deepEqual(pickHelperModel(ms, "other"), { id: "other", note: "" });
});

test("pickHelperModel picks highest native haiku", () => {
  const ms = [M("claude-sonnet-4"), M("claude-haiku-4-5"), M("claude-haiku-5-5", "x", true), M("claude-haiku-5-1")];
  assert.equal(pickHelperModel(ms, "").id, "claude-haiku-5-1");
  assert.equal(pickHelperModel(ms, "").note, "");
});

test("pickHelperModel falls back to first native then first model", () => {
  assert.equal(pickHelperModel([M("r1", "x", true), M("n1"), M("n2")], "").id, "n1");
  assert.equal(pickHelperModel([M("r1", "x", true), M("r2", "x", true)], "").id, "r1");
});

test("pickHelperModel notes a removed saved model", () => {
  const r = pickHelperModel([M("claude-haiku-4-5")], "gone");
  assert.deepEqual(r, { id: "claude-haiku-4-5", note: "Saved model no longer configured" });
});

test("pickHelperModel empty catalog", () => {
  assert.deepEqual(pickHelperModel([], ""), { id: "", note: "Add a model in Settings" });
  assert.deepEqual(pickHelperModel(undefined, "x"), { id: "", note: "Add a model in Settings" });
});

test("helperProviders and helperModelsFor keep catalog order", () => {
  const ms = [M("a", "p1"), M("b", "p2"), M("c", "p1")];
  assert.deepEqual(helperProviders(ms), ["p1", "p2"]);
  assert.deepEqual(helperModelsFor(ms, "p1").map((m) => m.id), ["a", "c"]);
});

test("docSrcdoc injects theme vars and keeps the CSP", () => {
  const s = docSrcdoc("<p>x</p>", "", { bg: "#111", fg: "#eee", dim: "#999", border: "#333", code: "#222", accent: "#0af" });
  assert.match(s, /--doc-bg:\s*#111/);
  assert.match(s, /--doc-accent:\s*#0af/);
  assert.ok(s.includes(`default-src 'none'; img-src data:; style-src 'unsafe-inline'`));
  assert.ok(docSrcdoc("x").includes("var(--doc-bg"));
});

test("pickHelperModel ignores date stamps in ids", () => {
  const a = [M("claude-3-haiku-20240307"), M("claude-3-5-haiku-20241022")];
  assert.equal(pickHelperModel(a, "").id, "claude-3-5-haiku-20241022");
  const b = [M("claude-haiku-4-5-20251001"), M("claude-haiku-5-5")];
  assert.equal(pickHelperModel(b, "").id, "claude-haiku-5-5");
});

test("docSrcdoc drops unsafe theme var values", () => {
  const s = docSrcdoc("x", "", { bg: "</style><script>alert(1)</script>", fg: "#eee" });
  assert.ok(!s.includes("<script>"));
  assert.ok(!s.includes("--doc-bg:"));
  assert.match(s, /--doc-fg:\s*#eee/);
});

test("sessionTabLists follows the since-set, falling back to everything when it is empty", () => {
  const es = [{ rel: "a.md", sinceStart: true }, { rel: "b.md", sinceStart: false }];
  assert.equal(sessionTabLists(es, "a.md"), true);
  assert.equal(sessionTabLists(es, "b.md"), false);
  assert.equal(sessionTabLists(es, "c.md"), false);
  const none = [{ rel: "a.md", sinceStart: false }, { rel: "b.md", sinceStart: false }];
  assert.equal(sessionTabLists(none, "b.md"), true);
  assert.equal(sessionTabLists(null, "a.md"), false);
});

test("showContents needs three headings", () => {
  assert.equal(showContents([]), false);
  assert.equal(showContents([{}, {}]), false);
  assert.equal(showContents([{}, {}, {}]), true);
  assert.equal(showContents(null), false);
});

test("docContentsSrcdoc adds the srcdoc base and the nav, and keeps the CSP", () => {
  const plain = docSrcdoc("<h2 id=\"h-1\">A</h2>", "", {});
  const nav = '<nav class="doc-contents" aria-label="Contents"><ol><li class="l2"><a href="#h-1">A</a></li></ol></nav>';
  const out = docContentsSrcdoc("<h2 id=\"h-1\">A</h2>", "", {}, nav);
  const csp = plain.match(/<meta http-equiv="Content-Security-Policy"[^>]*>/)[0];
  assert.ok(out.includes(csp), "CSP meta unchanged");
  assert.ok(out.includes('<base href="about:srcdoc">'), "base present");
  assert.ok(out.indexOf('<base href="about:srcdoc">') < out.indexOf("</head>"), "base in head");
  assert.ok(out.includes(nav), "nav present");
  assert.ok(out.includes('<main class="doc-main">'), "body wrapped");
});

test("docContentsSrcdoc refuses a nav that is not Go's shape", () => {
  const bad = '<nav class="doc-contents"><a href="https://evil.example">x</a></nav>';
  const out = docContentsSrcdoc("<p>x</p>", "", {}, bad);
  assert.ok(!out.includes("evil.example"));
  assert.ok(!out.includes("<base"), "no base without a valid nav");
});
