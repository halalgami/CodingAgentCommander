// Shared docs-library stubs (a spec file must not import another spec).
// Wails bindings do not exist in a plain browser, so stub window.go's App
// before any app script runs. Go does the rendering now, so the stub returns
// HTML — which also keeps these specs honest about the contract: the frontend
// must not care how the HTML was produced.
// opts.root overrides the resolved project root Go hands back in both listing
// stubs (defaults to "/Users/me/proj", matching FILES). opts.sessionCwd
// overrides SessionStats().cwd independently of that — "" reproduces a
// session card whose stats have not polled a cwd yet, the shape of the row-
// click-does-not-open defect. opts.allSinceStartFalse makes every entry in
// the session listing sinceStart: false, the shape of the empty-since-set
// defect (the session tab's fallback-to-everything path). opts.sessionCount
// and opts.historyCount widen ListSessions/ListProjects beyond the single-row
// default — the palette-crowding repro (Fix 3) needs enough rows ahead of
// the config commands to push documents out of the rendered top 12.
// opts.truncated marks both listings as cut at Go's cap. Each file's `type`
// (Go's DocEntry.type) defaults to "other". opts.projects adds more roots
// ({ root: files }) to the project listing/render stubs; window.__listDelay
// ({ root: ms }) delays a project listing, to stage a stale response.
export async function stubDocs(page, files, opts = {}) {
  const root = opts.root ?? "/Users/me/proj";
  const sessionCwd = "sessionCwd" in opts ? opts.sessionCwd : root;
  const allSinceStartFalse = !!opts.allSinceStartFalse;
  const sessionCount = opts.sessionCount ?? 1;
  const historyCount = opts.historyCount ?? 1;
  const truncated = !!opts.truncated;
  const projects = opts.projects ?? {};
  await page.addInitScript(({ seed, root, sessionCwd, allSinceStartFalse, sessionCount, historyCount, truncated, projects }) => {
    const store = { ...seed };
    window.__docStore = store;
    window.__listDelay = {};
    const storeFor = (r) => (r in projects ? projects[r] : store);
    window.__opened = [];
    window.runtime = window.runtime || {};
    window.runtime.BrowserOpenURL = (u) => { window.__url = u; };
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      // Entry 0 always resolves to exactly `root`, and has the highest
      // lastOpened, so pickDocRoot's "most recently opened" fallback still
      // picks the project FILES is stubbed against even when more rows exist.
      ListProjects: async () => Array.from({ length: historyCount }, (_, i) => ({
        folder: i === 0 ? root : `${root}-alt${i}`, label: i === 0 ? "proj" : `proj-alt${i}`,
        lastModelID: "claude-opus-4-8", lastOpened: 9 - i, openCount: 1, pinned: false, missing: false,
      })),
      // One session by default so a card renders with docs-open-w1 (the
      // session entry point), and its cwd matches FILES' root everywhere
      // else. sessionCount widens this for the palette-crowding repro.
      ListSessions: async () => Array.from({ length: sessionCount }, (_, i) => ({
        windowID: `w${i + 1}`, name: `w${i + 1}`, model: "claude-opus-4-8",
      })).filter((x) => !(window.__gone ?? []).includes(x.windowID)),
      SessionStats: async () => ({
        contextTokens: 1000, contextWindow: 1000000, band: "green",
        turns: 1, model: "claude-opus-4-8", provider: "anthropic", uptimeSeconds: 60,
        status: "active", remoteControl: false, cwd: sessionCwd,
      }),
      Config: async () => ([{ id: "claude-opus-4-8", label: "Opus 4.8", routed: false, ready: true }]),
      // Go sorts newest first; insertion order stands in for that here.
      ListProjectDocs: async (r) => {
        const s = storeFor(r);
        const ms = window.__listDelay[r] ?? 0;
        if (ms) await new Promise((res) => setTimeout(res, ms));
        return {
          entries: Object.keys(s).map((rel, i) => ({ rel, modTime: 1000 - i, size: 10, type: s[rel].type ?? "other" })),
          truncated,
          root: r in projects ? r : root,
        };
      },
      // Session-scoped listing carries the sinceStart flag. Every doc is
      // "since this session started" except old.md, which exists solely so
      // the session tab has something to hide -- unless allSinceStartFalse,
      // which reproduces a freshly launched session whose since-set is empty.
      ListSessionDocs: async (w) => (window.__sdCalls = (window.__sdCalls ?? 0) + 1, window.__sdLast = w, {
        entries: Object.keys(store).map((rel, i) => ({
          rel, modTime: 1000 - i, size: 10, type: store[rel].type ?? "other",
          sinceStart: allSinceStartFalse ? false : rel !== "old.md",
        })),
        truncated,
        root,
      }),
      RenderProjectDoc: async (r, rel) => {
        // Mirrors Go's own guard: an empty root is refused, not silently
        // accepted, so a component that forwards "" instead of the resolved
        // root fails here exactly as it would against the real binding. A rel
        // deleted from the store (and so from the listing) is refused too.
        if (!r) throw new Error("no project folder given");
        const d = storeFor(r)[rel];
        if (!d) throw new Error(`refusing to open ${rel}: it is not a path inside the project`);
        return { html: d.html, css: ".chroma{}", kind: d.kind ?? "markdown", lang: "", links: d.links ?? [], headings: d.headings ?? [], contentsHtml: d.contentsHtml ?? "" };
      },
      OpenProjectDoc: async (root, rel) => { window.__opened.push(rel); },
    });
  }, { seed: files, root, sessionCwd, allSinceStartFalse, sessionCount, historyCount, truncated, projects });
}

export const FILES = {
  "notes.md": {
    html: "<h1>Notes heading</h1><p>plain body text</p><p>link</p>",
    links: [{ text: "site", href: "https://example.com" }, { text: "next", href: "./other.md" }],
    type: "guide",
  },
  "other.md": { html: "<h1>Other heading</h1>", type: "guide" },
  "main.go": { html: '<pre><code><span class="k">package</span> main</code></pre>', kind: "text" },
  "inert.md": {
    html: "<h1>Inert</h1>",
    // javascript: and anchor-only are inert; ../../ climbs out of the project.
    links: [
      { text: "nope", href: "javascript:alert(1)" }, { text: "anchor", href: "#x" },
      { text: "escape", href: "../../outside.md" },
    ],
  },
  // Present only so the session tab has something to hide: ListSessionDocs
  // above marks every OTHER file sinceStart.
  "old.md": { html: "<h1>Old</h1>", type: "guide" },
};


export async function openDirect(page, rel) {
  await page.goto("/?nointro");
  await page.waitForFunction(() => typeof window.__openDoc === "function");
  await page.evaluate((r) => window.__openDoc("/Users/me/proj", r), rel);
}


// Reading mode collapses the list to a rail once a document is selected
// (docs-library spec, revision 2026-12-13). Tests that need the rows again
// open it the way a user does: the rail's ≡.
export async function showList(page) {
  const rail = page.getByTestId("docs-rail-list");
  if (await rail.count()) await rail.click();
  await page.getByTestId("docs-list").waitFor();
}
