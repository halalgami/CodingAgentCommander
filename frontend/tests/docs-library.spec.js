import { test, expect } from "@playwright/test";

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
        return { html: d.html, css: ".chroma{}", kind: d.kind ?? "markdown", lang: "", links: d.links ?? [] };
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

const frame = (page) => page.frameLocator('[data-testid="docs-frame"]');

// A dynamic import() of a .svelte.js module does not resolve against the vite
// preview build this suite runs on (the module is bundled, not served at its
// source path), so this drives the same open through the window.__openDoc
// seam App.svelte exposes in onMount -- the established pattern for reaching
// Go-fed state from a spec (see window.__app, window.__packgen).
export async function openDirect(page, rel) {
  await page.goto("/?nointro");
  await page.waitForFunction(() => typeof window.__openDoc === "function");
  await page.evaluate((r) => window.__openDoc("/Users/me/proj", r), rel);
}

async function openList(page, windowID = "", sinceOnly = false) {
  await page.goto("/?nointro");
  await page.waitForFunction(() => typeof window.__openDocsList === "function");
  await page.evaluate(([w, s]) => window.__openDocsList("/Users/me/proj", w, s), [windowID, sinceOnly]);
}

async function rowOrder(page) {
  return await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="docs-row-"]')].map((n) => n.dataset.testid));
}

test("a document renders in the reader", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-reader").locator(".crumb")).toHaveAttribute("title", "/Users/me/proj/notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
});

// The security invariant, asserted on the attribute rather than on behaviour.
// A MISSING attribute is no sandbox at all, which is why null is checked too.
test("the frame is sandboxed with nothing granted", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  const sandbox = await page.getByTestId("docs-frame").getAttribute("sandbox");
  expect(sandbox).not.toBeNull();
  expect(sandbox).toBe("");
});

// Layer two: the srcdoc carries a no-network CSP, and the theme variables
// passed into it do not displace it.
test("the frame document carries the no-network CSP", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  const srcdoc = await page.getByTestId("docs-frame").getAttribute("srcdoc");
  expect(srcdoc).toContain(`content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"`);
  expect(srcdoc).toContain("--doc-bg:");
});

// The palette is the only way in for a real user, and its rows arrive two
// async hops after ⌘K (ListProjects -> histItems -> effect -> ListProjectDocs),
// so every case waits for the row rather than racing it.
async function openViaPalette(page, rel) {
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await expect(page.getByTestId("palette")).toBeVisible();
  await page.getByTestId("palette-input").fill(rel);
  await expect(page.getByTestId("palette").getByRole("button", { name: new RegExp("Doc: " + rel) })).toBeVisible();
  await page.keyboard.press("Enter");
}

test("a document opens from the palette", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
});

// Docs must not crowd out the palette's commands: they are pushed last, and
// the palette renders only twelve rows.
test("the palette still offers its commands when many documents exist", async ({ page }) => {
  await stubDocs(page, {
    ...FILES,
    ...Object.fromEntries(Array.from({ length: 30 }, (_, i) => [`filler${i}.md`, { html: "<p>f</p>" }])),
  });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  // The row's accessible name concatenates the label and hint spans with no
  // separator text node ("Settings" + "config" -> "Settings config"), so the
  // match anchors on the label prefix rather than the exact string.
  await expect(page.getByTestId("palette").getByRole("button", { name: /^Settings\b/ })).toBeVisible();
});

// Fix 3: docs are pushed last so they never evict a command — correct — but
// that also means a busy palette (enough sessions/history rows to fill the
// rendered top 12 on their own) shows NO document ever, so nobody browsing
// ⌘K with an empty query discovers documents exist at all. 6 sessions + 2
// history rows (8 rows) plus the 4 config commands is exactly 12 -- enough to
// crowd out every doc under the old "always last" placement. The fix must
// show a few recent docs BEFORE the config rows for an empty query, while
// still leaving at least one config command (Settings) on screen.
test("the palette surfaces recent documents with an empty query, without hiding Settings", async ({ page }) => {
  await stubDocs(page, FILES, { sessionCount: 6, historyCount: 2 });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await expect(page.getByTestId("palette")).toBeVisible();
  // Two async hops (ListProjects -> histItems -> effect -> ListProjectDocs)
  // stand between ⌘K and the doc rows landing, so wait rather than race.
  await expect(page.getByTestId("palette").getByRole("button", { name: /^Doc: /}).first()).toBeVisible();
  await expect(page.getByTestId("palette").getByRole("button", { name: /^Settings\b/ })).toBeVisible();
});

// The non-empty-query path already lets fuzzy scoring rank a matching doc in
// regardless of recency; this locks that in as the query-driven counterpart
// to the empty-query fix above -- old.md is the LEAST recent of the five
// FILES entries, so it would be the last doc considered under any recency cap.
test("the palette finds a document by search even when it is not among the most recent", async ({ page }) => {
  await stubDocs(page, FILES, { sessionCount: 6, historyCount: 2 });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette-input").fill("old.md");
  await expect(page.getByTestId("palette").getByRole("button", { name: /^Doc: old\.md/ })).toBeVisible();
});

// Reading scope is wider than markdown (spec R2.3): a source file opens, and
// Go's highlighting classes survive into the frame.
test("a source file opens with highlighting", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "main.go");
  await expect(frame(page).locator("pre code span")).toHaveCount(1);
});

// Go strips hrefs, so nothing in the frame is clickable at all — this is the
// frontend half of that contract.
test("the rendered frame contains no anchors to click", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  const html = await frame(page).locator("body").innerHTML();
  expect(html.toLowerCase()).not.toContain("href=");
  expect(html.toLowerCase()).not.toContain("<script");
});

// The link list is a popover behind the reader bar's "Links (n)" button, so
// it claims no reader height until asked for.
test("an external link goes to the OS browser, a relative link opens in the reader", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await page.getByRole("button", { name: /Links \(2\)/ }).click();
  await expect(page.getByTestId("docs-links")).toBeVisible();
  await page.getByTestId("docs-link-0").click();          // "site" -> external
  expect(await page.evaluate(() => window.__url)).toBe("https://example.com");
  await page.getByRole("button", { name: /Links \(2\)/ }).click();
  await page.getByTestId("docs-link-1").click();          // "next" -> ./other.md
  await expect(frame(page).locator("h1")).toHaveText("Other heading");
});

test("the link list is closed until opened, and names its count", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  const toggle = page.getByRole("button", { name: /Links \(2\)/ });
  await expect(toggle).toBeVisible();
  await expect(page.getByTestId("docs-links")).not.toBeVisible();
  await toggle.click();
  await expect(page.getByTestId("docs-links")).toBeVisible();
});

// javascript: and anchor-only links are classified inert, and a relative link
// that climbs out of the project resolves to nothing — neither is offered, so
// the list is never a way to reach what the sanitizer or the guard refuses.
// inert.md has zero offered links, so no Links button renders at all.
test("inert and out-of-project links are not offered", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "inert.md");
  await expect(frame(page).locator("h1")).toHaveText("Inert");
  await expect(page.getByRole("button", { name: /Links \(/ })).toHaveCount(0);
  expect(await page.getByTestId("docs-links").locator("button").count()).toBe(0);
});

test("Refresh re-reads a document changed on disk", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await page.evaluate(() => { window.__docStore["notes.md"] = { html: "<h1>Rewritten heading</h1>" }; });
  await page.getByTestId("docs-refresh").click();
  await expect(frame(page).locator("h1")).toHaveText("Rewritten heading");
});

test("Copy path yields a path the OS would accept", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await page.getByTestId("docs-copy-path").click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("/Users/me/proj/notes.md");
});

test("Open externally hands the document to Go", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await page.getByTestId("docs-open-external").click();
  expect(await page.evaluate(() => window.__opened)).toEqual(["notes.md"]);
});

// The refusal path is the one that matters most for binary and oversized
// files: readable, and with the escape hatch still on screen (spec R2.3).
test("a refused render shows the refusal and keeps the escape hatch", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await page.evaluate(() => { delete window.__docStore["notes.md"]; });
  await page.getByTestId("docs-refresh").click();
  await expect(page.getByTestId("docs-reader-error")).toContainText("refusing to open");
  await expect(page.getByTestId("docs-open-external")).toBeVisible();
});

test("deleted doc shows error and refresh recovers", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await page.getByTestId("docs-row-notes.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  const saved = await page.evaluate(() => {
    const d = window.__docStore["notes.md"];
    delete window.__docStore["notes.md"];
    return d;
  });
  await page.getByTestId("docs-refresh").click();
  await expect(page.getByTestId("docs-reader-error")).toContainText("refusing to open");
  await expect(page.getByTestId("docs-row-notes.md")).toHaveCount(0); // gone from the re-read listing
  await page.evaluate((d) => { window.__docStore["notes.md"] = d; }, saved);
  await page.getByTestId("docs-refresh").click();
  await expect(page.getByTestId("docs-reader-error")).toHaveCount(0);
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
});

test("Escape closes the drawer from the chrome", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await page.getByTestId("docs-refresh").focus();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("docs-library")).not.toBeVisible();
});

// Fix 1: the iframe must flex-fill the panel's height so there is one scroll
// region (inside the frame), not two nested ones with dead space below.
// Asserted as a real measurement of the rendered boxes, not a CSS string.
test("the document frame fills most of the panel's height, leaving little dead space", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  const libBox = await page.getByTestId("docs-library").boundingBox();
  const frameBox = await page.getByTestId("docs-frame").boundingBox();
  // 0.6 would be satisfied by a fixed `height: 60vh`, so the threshold has to
  // be above it or the test passes on the old bug.
  expect(frameBox.height).toBeGreaterThan(libBox.height * 0.75);
  const deadSpaceBelow = (libBox.y + libBox.height) - (frameBox.y + frameBox.height);
  expect(deadSpaceBelow).toBeLessThanOrEqual(120);
});

// The library is a wide panel; the shell's ordinary drawer stays narrow.
test("the library is wider than an ordinary drawer", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  const docBox = await page.getByTestId("docs-library").boundingBox();
  expect(docBox.width).toBeGreaterThan(600);

  await page.getByTestId("docs-close").click();
  await expect(page.getByTestId("docs-library")).not.toBeVisible();
  await page.getByTestId("open-settings").click();
  const settingsBox = await page.getByTestId("drawer-settings").boundingBox();
  expect(settingsBox.width).toBeLessThan(500); // the shell's default is untouched
});

// Focus and Escape behaviour is load-bearing and has shipped a bug twice:
// Escape must still close when a click has parked focus on <body>.
test("the library closes on Escape when focus has fallen to the body", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.evaluate(() => document.activeElement?.blur());
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("docs-library")).not.toBeVisible();
});

// Ported from "the document view offers a way back to the index": there is no
// separate index any more — the list stays beside the open document.
test("the list stays beside an opened document", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-notes.md")).toHaveAttribute("aria-current", "true");
});

test("the titlebar advertises the palette and opens it", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await expect(page.getByTestId("open-palette")).toContainText("⌘K");
  await page.getByTestId("open-palette").click();
  await expect(page.getByTestId("palette")).toBeVisible();
});

test("the library lists documents and opens one", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await page.getByTestId("docs-row-notes.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
});

test("the library searches by path", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await page.getByTestId("docs-search").fill("other");
  await expect(page.getByTestId("docs-row-other.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-notes.md")).not.toBeVisible();
});

test("opening a doc keeps the list and search", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await page.getByTestId("docs-search").fill("notes");
  await page.getByTestId("docs-row-notes.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await expect(page.getByTestId("docs-search")).toHaveValue("notes");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-other.md")).not.toBeVisible();
});

test("card opens library on This session tab", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toHaveAttribute("data-layout", "drawer");
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
});

// A filter that hides things silently is the same lie as a silent truncation
// cap, so the tabs carry their counts: 4 changed this session, 5 in all.
test("the session tab hides older docs and says how many", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page, "w1", true);
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();     // sinceStart
  await expect(page.getByTestId("docs-row-old.md")).not.toBeVisible();   // older
  await expect(page.getByTestId("docs-tab-session")).toContainText("4");
  await expect(page.getByTestId("docs-tab-all")).toContainText("5");
  await page.getByTestId("docs-tab-all").click();
  await expect(page.getByTestId("docs-row-old.md")).toBeVisible();
});

// The session tab is offered only when the library was opened for a session.
test("the session tab is absent without a session", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await expect(page.getByTestId("docs-tab-recent")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("docs-tab-session")).toHaveCount(0);
});

// Fix 4 (cosmetic): the "changed since this session started" pip must read as
// a separate mark, not glue itself to the filename. Measured as the real
// rendered gap between the end of the filename text and the pip glyph.
test("the changed-since pip reads as a separate mark from the filename", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page, "w1", true);
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  const gap = await page.evaluate(() => {
    const row = document.querySelector('[data-testid="docs-row-notes.md"]');
    const pip = row.querySelector(".pip");
    const range = document.createRange();
    range.selectNodeContents(pip.previousSibling); // the filename text node
    const textRect = range.getBoundingClientRect();
    const pipRect = pip.getBoundingClientRect();
    return pipRect.left - textRect.right;
  });
  expect(gap).toBeGreaterThan(2);
});

// Defect: a freshly launched session has nothing at or after its launch time,
// so the since-set is EMPTY. The session tab falls back to showing everything
// with a visible note, rather than an empty list.
test("the session tab falls back to showing everything when nothing changed since launch", async ({ page }) => {
  await stubDocs(page, FILES, { allSinceStartFalse: true });
  await openList(page, "w1", true);
  await expect(page.getByTestId("docs-filter-fallback")).toBeVisible();
  await expect(page.getByTestId("docs-filter-fallback")).toContainText(
    "Nothing changed since this session started — showing all",
  );
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-old.md")).toBeVisible();

  // Leaving the session tab leaves the note behind: there is nothing to
  // explain once the session scope itself is off.
  await page.getByTestId("docs-tab-recent").click();
  await expect(page.getByTestId("docs-filter-fallback")).not.toBeVisible();
  await expect(page.getByTestId("docs-row-old.md")).toBeVisible();
});

test("the session tab does not fall back when something changed since launch", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page, "w1", true);
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await expect(page.getByTestId("docs-filter-fallback")).not.toBeVisible();
  await expect(page.getByTestId("docs-row-old.md")).not.toBeVisible();
});

// Defect: SessionCard passes stat?.cwd ?? "", and app.stats[windowID] may not
// have polled yet, so the library root can be "". The LIST still works (Go
// resolves the session's cwd from the registry), but the reader must use the
// root Go itself validated (listing.root), not the empty one.
test("a row click opens even when the session's cwd has not been polled yet", async ({ page }) => {
  await stubDocs(page, FILES, { sessionCwd: "" });
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-project")).toHaveAttribute("title", "/Users/me/proj");
  await page.getByTestId("docs-row-notes.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
});

test("a session card offers its documents", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
});

test("an empty project says so", async ({ page }) => {
  await stubDocs(page, {});
  await openList(page);
  await expect(page.getByTestId("docs-empty")).toBeVisible();
});

test("a truncated listing says so", async ({ page }) => {
  await stubDocs(page, FILES, { truncated: true });
  await openList(page);
  await expect(page.getByTestId("docs-list-truncated")).toBeVisible();
});

test("All tab groups by type in table order", async ({ page }) => {
  // Listing order (newest first) deliberately differs from the table order.
  await stubDocs(page, {
    "x.log": { html: "<p>x</p>", type: "other" },
    "config.json": { html: "<p>c</p>", type: "data" },
    "README.md": { html: "<h1>R</h1>", type: "guide" },
    "docs/plans/b-plan.md": { html: "<h1>P</h1>", type: "plan" },
    "docs/specs/a-design.md": { html: "<h1>S</h1>", type: "spec" },
    "docs/specs/c-design.md": { html: "<h1>S2</h1>", type: "spec" },
  });
  await openList(page);
  // Groups appear on All only.
  await expect(page.getByTestId("docs-row-x.log")).toBeVisible();
  await expect(page.locator('[data-testid^="docs-group-"]')).toHaveCount(0);
  await page.getByTestId("docs-tab-all").click();
  await expect(page.getByTestId("docs-group-spec")).toBeVisible();
  const groups = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="docs-group-"]')].map((n) => n.dataset.testid));
  expect(groups).toEqual(["docs-group-spec", "docs-group-plan", "docs-group-guide", "docs-group-data", "docs-group-other"]);
  await expect(page.getByTestId("docs-group-spec")).toContainText("2");
  // A row shows its basename, with the directory dimmed separately.
  await expect(page.getByTestId("docs-row-docs/specs/a-design.md").locator(".fn")).toHaveText("a-design.md");
  await expect(page.getByTestId("docs-row-docs/specs/a-design.md").locator(".dir")).toHaveText("docs/specs");
  // A group header collapses its rows.
  await page.getByTestId("docs-group-spec").click();
  await expect(page.getByTestId("docs-row-docs/specs/a-design.md")).toHaveCount(0);
  await expect(page.getByTestId("docs-row-docs/plans/b-plan.md")).toBeVisible();
});

test("pin moves a doc to the top of Recent and survives reload", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  expect((await rowOrder(page))[0]).toBe("docs-row-notes.md"); // newest first
  await page.getByTestId("docs-row-old.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Old");
  await expect(page.getByTestId("docs-pin-toggle")).toHaveAttribute("aria-pressed", "false");
  await page.getByTestId("docs-pin-toggle").click();
  await expect(page.getByTestId("docs-pin-toggle")).toHaveAttribute("aria-pressed", "true");
  await expect.poll(async () => (await rowOrder(page))[0]).toBe("docs-row-old.md");

  await page.reload();
  await page.waitForFunction(() => typeof window.__openDocsList === "function");
  await page.evaluate(() => window.__openDocsList("/Users/me/proj", "", false));
  await expect(page.getByTestId("docs-row-old.md")).toBeVisible();
  expect((await rowOrder(page))[0]).toBe("docs-row-old.md");
});

test("pop-out switches layout and Esc returns to drawer", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  const libEl = page.getByTestId("docs-library");
  await expect(libEl).toHaveAttribute("data-layout", "drawer");
  const drawerBox = await libEl.boundingBox();
  expect(drawerBox.x).toBeGreaterThan(100); // the session sidebar stays visible
  await page.getByTestId("docs-popout").click();
  await expect(libEl).toHaveAttribute("data-layout", "main");
  const mainBox = await libEl.boundingBox();
  expect(mainBox.x).toBe(0);                // covers the session sidebar too
  expect(mainBox.width).toBeGreaterThan(drawerBox.width);
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await page.getByTestId("docs-refresh").focus();
  await page.keyboard.press("Escape");
  await expect(libEl).toBeVisible();
  await expect(libEl).toHaveAttribute("data-layout", "drawer");
  // ⤢ toggles both ways.
  await page.getByTestId("docs-popout").click();
  await expect(libEl).toHaveAttribute("data-layout", "main");
  await page.getByTestId("docs-popout").click();
  await expect(libEl).toHaveAttribute("data-layout", "drawer");
});

test("in-doc link selects target in the library", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await page.getByTestId("docs-row-notes.md").click();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
  await page.getByRole("button", { name: /Links \(2\)/ }).click();
  await page.getByTestId("docs-link-1").click(); // ./other.md
  await expect(frame(page).locator("h1")).toHaveText("Other heading");
  await expect(page.getByTestId("docs-row-other.md")).toHaveAttribute("aria-current", "true");
  await expect(page.getByTestId("docs-row-notes.md")).not.toHaveAttribute("aria-current", "true");
});

// Review fix: a listing that resolves for a project the library has already
// left must not decide the root. A's slow refresh lands after B's listing;
// the reader must still show B's README, never A's file of the same name.
test("a stale listing from the previous project does not hijack the reader", async ({ page }) => {
  await stubDocs(page, { "README.md": { html: "<h1>A readme</h1>" } }, {
    projects: { "/Users/me/projB": { "README.md": { html: "<h1>B readme</h1>" } } },
  });
  await openList(page);
  await page.getByTestId("docs-row-README.md").click();
  await expect(frame(page).locator("h1")).toHaveText("A readme");
  await page.evaluate(() => { window.__listDelay["/Users/me/proj"] = 1200; });
  await page.getByTestId("docs-refresh").click();          // slow A listing in flight
  await page.evaluate(() => window.__openDoc("/Users/me/projB", "README.md"));
  await expect(page.getByTestId("docs-project")).toHaveAttribute("title", "/Users/me/projB");
  await expect(frame(page).locator("h1")).toHaveText("B readme");
  await page.waitForTimeout(1500);                         // A's listing has now resolved
  await expect(page.getByTestId("docs-project")).toHaveAttribute("title", "/Users/me/projB");
  await expect(frame(page).locator("h1")).toHaveText("B readme");
});

test("the library opens with focus in the search box", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await expect(page.getByTestId("docs-search")).toBeFocused();
});

// The list renders at most 200 rows; a cut it makes is said out loud, and the
// tab and group counts still count everything.
test("the row cap shows a note and counts stay uncapped", async ({ page }) => {
  await stubDocs(page, Object.fromEntries(Array.from({ length: 230 }, (_, i) => [`f${i}.md`, { html: "<p>f</p>" }])));
  await openList(page);
  await expect(page.getByTestId("docs-list-capped")).toContainText("Showing 200 of 230");
  await expect(page.locator('[data-testid^="docs-row-"]')).toHaveCount(200);
  await page.getByTestId("docs-tab-all").click();
  await expect(page.getByTestId("docs-tab-all")).toContainText("230");
  await expect(page.getByTestId("docs-group-other")).toContainText("230");
  await page.getByTestId("docs-search").fill("f22");       // f22, f220..f229
  await expect(page.getByTestId("docs-list-capped")).toHaveCount(0);
});

test("a corrupt pin entry is replaced, not crashed on", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.addInitScript(() => {
    localStorage.setItem("commander.prefs.v2", JSON.stringify({ docPins: { "/Users/me/proj": "notes.md" } }));
  });
  await openList(page);
  await page.getByTestId("docs-row-old.md").click();
  await page.getByTestId("docs-pin-toggle").click();
  await expect(page.getByTestId("docs-pin-toggle")).toHaveAttribute("aria-pressed", "true");
  expect((await rowOrder(page))[0]).toBe("docs-row-old.md");
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem("commander.prefs.v2")).docPins);
  expect(saved["/Users/me/proj"]).toEqual(["old.md"]);
});

// Entry points (spec "Entry points"): card badge, palette rows, ⌘⇧O.
test("card badge counts changed docs and hides at zero", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  // FILES has four sinceStart docs (everything but old.md).
  await expect(page.getByTestId("docs-badge-w1")).toHaveText("4");
  // The throttle: the 5 s poll must not refetch within 30 s.
  await page.waitForTimeout(6000);
  expect(await page.evaluate(() => window.__sdCalls)).toBe(1);
});

test("card badge is hidden at zero", async ({ page }) => {
  await stubDocs(page, FILES, { allSinceStartFalse: true });
  await page.goto("/?nointro");
  await expect(page.getByTestId("docs-open-w1")).toBeVisible();
  await page.waitForFunction(() => window.__sdCalls >= 1);
  await expect(page.getByTestId("docs-badge-w1")).toHaveCount(0);
});

test("palette doc row opens library with list visible", async ({ page }) => {
  await stubDocs(page, FILES);
  await openViaPalette(page, "notes.md");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-tab-recent")).toBeVisible();
  await expect(frame(page).locator("h1")).toHaveText("Notes heading");
});

test("palette Open Documents library command opens the Recent tab", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette-input").fill("Open Documents library");
  await page.getByTestId("palette").getByRole("button", { name: /Open Documents library/ }).click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-tab-recent")).toHaveAttribute("aria-selected", "true");
});

test("palette Docs: project row opens All tab for that folder", async ({ page }) => {
  await stubDocs(page, FILES, { historyCount: 2, projects: { "/Users/me/proj-alt1": { "alt.md": { html: "<h1>Alt</h1>", type: "guide" } } } });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette-input").fill("Docs: proj-alt1");
  await page.getByTestId("palette").getByRole("button", { name: /Docs: .*proj-alt1/ }).click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-tab-all")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("docs-row-alt.md")).toBeVisible();
});

test("cmd-shift-O toggles the library", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+Shift+KeyO");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-tab-recent")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Meta+Shift+KeyO");
  await expect(page.getByTestId("docs-library")).toHaveCount(0);
});

test("a vanished session loses its badge count", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await expect(page.getByTestId("docs-badge-w1")).toHaveText("4");
  await page.evaluate(() => { window.__gone = ["w1"]; });
  await expect.poll(() => page.evaluate(() => "w1" in window.__app.docChanged), { timeout: 15000 }).toBe(false);
});

test("Doc rows rank ahead of Docs: project rows past the cap", async ({ page }) => {
  await stubDocs(page, FILES, { historyCount: 14 });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette-input").fill("docs");
  await expect(page.getByTestId("palette").getByRole("button", { name: /^Doc: notes\.md/ })).toBeVisible();
});

// Final review: entry points are project-wide, ⌘⇧O follows the open drawer.
test("Docs: <project> after a session card shows that project, not the card's", async ({ page }) => {
  await stubDocs(page, FILES, { historyCount: 2, projects: { "/Users/me/proj-alt1": { "alt.md": { html: "<h1>Alt</h1>", type: "guide" } } } });
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-project")).toHaveText("proj");
  await page.getByTestId("docs-close").click();
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette-input").fill("Docs: proj-alt1");
  await page.getByTestId("palette").getByRole("button", { name: /Docs: .*proj-alt1/ }).click();
  await expect(page.getByTestId("docs-project")).toHaveAttribute("title", "/Users/me/proj-alt1");
  await expect(page.getByTestId("docs-row-alt.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-notes.md")).toHaveCount(0);
});

test("cmd-shift-O reopens the library after another drawer replaced it", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+Shift+KeyO");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.evaluate(() => { window.__app.drawer = "history"; });
  await expect(page.getByTestId("docs-library")).toHaveCount(0);
  await page.evaluate(() => { window.__app.drawer = null; });
  await page.keyboard.press("Meta+Shift+KeyO");
  await expect(page.getByTestId("docs-library")).toBeVisible();
});

test("the palette offers Documents in another project… with an empty query", async ({ page }) => {
  await stubDocs(page, FILES, { historyCount: 2 });
  await page.goto("/?nointro");
  await page.keyboard.press("Meta+KeyK");
  await page.getByTestId("palette").getByRole("button", { name: /^Documents in another project…/ }).click();
  await expect(page.getByTestId("palette-input")).toHaveValue("Docs: ");
  await expect(page.getByTestId("palette").getByRole("button", { name: /Docs: .*proj-alt1/ })).toBeVisible();
});

test("opening a document from outside the list clears a leftover search", async ({ page }) => {
  await stubDocs(page, FILES);
  await openList(page);
  await page.getByTestId("docs-search").fill("other");
  await expect(page.getByTestId("docs-row-notes.md")).toHaveCount(0);
  await page.evaluate(() => window.__openDoc("/Users/me/proj", "notes.md"));
  await expect(page.getByTestId("docs-search")).toHaveValue("");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
});

// Owner decision (2026-11-30): the drawer leaves the session list usable --
// no dimming over the sidebar, and another card's 📄 switches the library to
// that session instead of closing it. The pop-out still covers the sidebar.
test("the session list stays clickable with the library open; another card's 📄 switches it", async ({ page }) => {
  await stubDocs(page, FILES, { sessionCount: 2 });
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
  await expect.poll(() => page.evaluate(() => window.__sdLast)).toBe("w1");
  await page.getByTestId("docs-tab-recent").click();
  // A real click: Playwright refuses it if anything sits on top of the card.
  await page.getByTestId("docs-open-w2").click({ timeout: 3000 });
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
  await expect.poll(() => page.evaluate(() => window.__sdLast)).toBe("w2");
});

test("nothing of the drawer covers the session sidebar", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toHaveAttribute("data-layout", "drawer");
  const side = await page.getByTestId("sidebar").boundingBox();
  const sideRight = side.x + side.width;
  const panel = await page.getByTestId("docs-library").boundingBox();
  expect(panel.x).toBeGreaterThanOrEqual(sideRight);
  const backdrop = page.getByTestId("docs-backdrop");
  if (await backdrop.count()) {
    const b = await backdrop.boundingBox();
    expect(b.x).toBeGreaterThanOrEqual(sideRight);
  }
});

// A window wide enough to leave terminal between the sidebar and the drawer:
// that strip keeps today's click-outside-to-close.
test("a click on the terminal beside the drawer still closes it", async ({ page }) => {
  await page.setViewportSize({ width: 1700, height: 800 });
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  const side = await page.getByTestId("sidebar").boundingBox();
  const panel = await page.getByTestId("docs-library").boundingBox();
  expect(panel.x - (side.x + side.width)).toBeGreaterThan(40);
  await page.mouse.click(panel.x - 20, panel.y + panel.height / 2);
  await expect(page.getByTestId("docs-library")).toHaveCount(0);
});

test("the pop-out still covers the sidebar", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await page.getByTestId("docs-popout").click();
  await expect(page.getByTestId("docs-library")).toHaveAttribute("data-layout", "main");
  const panel = await page.getByTestId("docs-library").boundingBox();
  expect(panel.x).toBe(0);
});

// Opening a document the session tab does not list moves to Recent, so the
// selected row is visible; one it does list keeps the session tab.
test("openDoc on the session tab switches to Recent when the doc is not in the session listing", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("docs-row-notes.md")).toBeVisible();
  await page.evaluate(() => window.__openDoc("/Users/me/proj", "other.md"));
  await expect(page.getByTestId("docs-row-other.md")).toHaveAttribute("aria-current", "true");
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
  await page.evaluate(() => window.__openDoc("/Users/me/proj", "old.md"));
  await expect(page.getByTestId("docs-tab-recent")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("docs-row-old.md")).toBeVisible();
  await expect(page.getByTestId("docs-row-old.md")).toHaveAttribute("aria-current", "true");
  // Choosing the session tab by hand afterwards is not undone.
  await page.getByTestId("docs-tab-session").click();
  await expect(page.getByTestId("docs-tab-session")).toHaveAttribute("aria-selected", "true");
});

// Review fix round: the drawer is non-modal (the sidebar beside it is live);
// the pop-out over everything stays modal.
test("aria-modal is set only in the pop-out layout", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  const libEl = page.getByTestId("docs-library");
  await expect(libEl).toHaveAttribute("data-layout", "drawer");
  await expect(libEl).not.toHaveAttribute("aria-modal", "true");
  await page.getByTestId("docs-popout").click();
  await expect(libEl).toHaveAttribute("aria-modal", "true");
});

test("Escape closes the drawer after a click in the session sidebar", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.getByTestId("new-group").click();          // focus in a sidebar input:
  await expect(page.getByTestId("new-group-input")).toBeFocused();
  await page.keyboard.press("Escape");                  // its own Esc, not the library's
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.getByTestId("session-name").first().click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("docs-library")).toHaveCount(0);
});

test("the backdrop leaves the sidebar resize divider uncovered", async ({ page }) => {
  await page.setViewportSize({ width: 1700, height: 800 });
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  const div = await page.getByTestId("sidebar-divider").boundingBox();
  const b = await page.getByTestId("docs-backdrop").boundingBox();
  const panel = await page.getByTestId("docs-library").boundingBox();
  expect(div.width).toBeGreaterThan(0);
  expect(b.x).toBeGreaterThanOrEqual(div.x + div.width);
  expect(panel.x).toBeGreaterThanOrEqual(div.x + div.width);
});

// Keyboard way out (owner: "fix the keyboard trap too"). Esc in the terminal
// belongs to the terminal (it interrupts Claude), so the library never takes
// it there; ⌘⇧O is the way out, and the close control says so.
test("cmd-shift-O closes the library from the real terminal; Esc there does not", async ({ page }) => {
  await stubDocs(page, FILES);
  await page.goto("/?nointro");
  await page.evaluate(() => { window.__app.sessionKey = "w1:1"; window.__app.view = "terminal"; });
  await expect(page.locator(".xterm")).toBeVisible();
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.locator(".xterm-helper-textarea").focus();
  expect(await page.evaluate(() => document.activeElement.classList.contains("xterm-helper-textarea"))).toBe(true);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.keyboard.press("Meta+Shift+KeyO");
  await expect(page.getByTestId("docs-library")).toHaveCount(0);
});

test("the close control advertises Esc and cmd-shift-O", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  const close = page.getByTestId("docs-close");
  await expect(close).toHaveAttribute("title", "Close (Esc, ⌘⇧O)");
  await expect(close).toHaveAttribute("aria-keyshortcuts", "Escape Meta+Shift+O");
});

// Esc during a sidebar card drag cancels the drag and nothing else.
test("Escape during a sidebar card drag cancels the drag but keeps the library open", async ({ page }) => {
  await stubDocs(page, FILES, { sessionCount: 2 });
  await page.goto("/?nointro");
  await page.getByTestId("docs-open-w1").click();
  await expect(page.getByTestId("docs-library")).toBeVisible();
  const from = page.getByTestId("session-name").first();
  const a = await from.boundingBox();
  await page.mouse.move(a.x + 20, a.y + a.height / 2);
  await page.mouse.down();
  await page.mouse.move(a.x + 22, a.y + a.height / 2 + 30, { steps: 6 });
  await expect(page.locator("li.lifted")).toHaveCount(1);   // the drag is live
  await page.keyboard.press("Escape");
  await expect(page.locator("li.lifted")).toHaveCount(0);   // drag cancelled
  await expect(page.getByTestId("docs-library")).toBeVisible();
  await page.mouse.up();
  await expect(page.getByTestId("docs-library")).toBeVisible();
});

// The pop-out is modal: Tab and Shift-Tab cycle inside it, the sandboxed
// document frame included as a stop, and focus never escapes through it.
async function tabCycle(page, key) {
  const seen = [];
  for (let i = 0; i < 40; i++) {
    await page.keyboard.press(key);
    const r = await page.evaluate(() => {
      const a = document.activeElement;
      const p = document.querySelector('[data-testid="docs-library"]');
      return { inside: !!a && a !== document.body && p.contains(a), id: a?.dataset?.testid ?? a?.tagName ?? "" };
    });
    expect(r.inside, `${key} #${i + 1} left the panel (on ${r.id})`).toBe(true);
    seen.push(r.id);
  }
  return seen;
}

// A document with its own focusable links: Tab walks into the frame's
// content, and the keys pressed there never reach the panel's handler.
const LINKED = { ...FILES, "links.md": { html: '<h1>Linked</h1><p><a href="#a">one</a> <a href="#b">two</a></p>', type: "guide" } };
for (const helper of [true, false]) {
  test(`pop-out Tab and Shift-Tab cycle within the panel, through the document frame (helper ${helper ? "shown" : "hidden"})`, async ({ page }) => {
    await stubDocs(page, LINKED);
    await openDirect(page, "links.md");
    await expect(frame(page).locator("h1")).toHaveText("Linked");
    await page.getByTestId("docs-popout").click();
    await expect(page.getByTestId("docs-library")).toHaveAttribute("data-layout", "main");
    if (!helper) {
      await page.getByTestId("helper-toggle").click();
      await expect(page.getByTestId("docs-helper-slot")).toHaveCount(0);
    }
    await page.getByTestId("docs-search").focus();
    const fwd = await tabCycle(page, "Tab");
    expect(fwd).toContain("docs-frame");
    expect(fwd).toContain("docs-close");
    const back = await tabCycle(page, "Shift+Tab");
    expect(back).toContain("docs-frame");
    expect(back).toContain("docs-close");
  });
}

test("pop-out Tab from the last control wraps to the first", async ({ page }) => {
  await stubDocs(page, FILES);
  await openDirect(page, "notes.md");
  await page.getByTestId("docs-popout").click();
  await expect(page.getByTestId("docs-library")).toHaveAttribute("data-layout", "main");
  await page.getByTestId("helper-ask-run").evaluate((b) => { b.disabled = false; b.focus(); });
  // The helper's ask button is the panel's last control in DOM order.
  await page.keyboard.press("Tab");
  await expect(page.getByTestId("helper-toggle")).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(page.getByTestId("helper-ask-run")).toBeFocused();
});
