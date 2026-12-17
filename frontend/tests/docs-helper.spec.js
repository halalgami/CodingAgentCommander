import { test, expect } from "@playwright/test";

// The doc helper column (spec "Doc helper" → "UI"). Self-contained stubs: a
// spec file must not import another spec file, so the small slice of the
// docs-library stub this needs is repeated here.
//
// window.__helper is the fake Go side: per-doc views keyed "root::rel", the
// runs/cancels/state calls the UI made, and the registered "dochelper:done"
// handlers. window.__finish(...) plays Go finishing a call: it updates the
// saved view first (Go removes the call before emitting) and then invokes the
// handlers the way the Wails runtime would.
const ROOT = "/Users/me/proj";

// Reading mode folds the list to a rail once a document is open; a row click
// opens it first, the way a user would.
async function clickRow(page, rel) {
  const rail = page.getByTestId("docs-rail-list");
  if (await rail.count()) await rail.click();
  await page.getByTestId(`docs-row-${rel}`).click();
}
const FILES = {
  "notes.md": { html: "<h1>Notes</h1>" },
  "other.md": { html: "<h1>Other</h1>" },
};
const CATALOG = [
  { id: "claude-haiku-4-5", label: "Haiku 4.5", provider: "anthropic", routed: false },
  { id: "claude-haiku-5-5", label: "Haiku 5.5", provider: "anthropic", routed: false },
  { id: "claude-opus-4-8", label: "Opus 4.8", provider: "anthropic", routed: false },
  { id: "glm-5", label: "Ollama · GLM 5", provider: "ollama-cloud", routed: true },
];

async function stub(page, opts = {}) {
  await page.addInitScript(({ root, files, catalog, views, prefs }) => {
    // Seed prefs once per tab, so a reload sees what the UI itself saved.
    if (prefs && !sessionStorage.getItem("__seeded")) {
      localStorage.setItem("commander.prefs.v2", JSON.stringify(prefs));
      sessionStorage.setItem("__seeded", "1");
    }
    const blank = () => ({ summary: null, caveats: null, asks: [], currentHash: "h1", running: [], tooLarge: false, sizeKB: 1 });
    const H = (window.__helper = { views: {}, runs: [], cancels: [], stateCalls: [], delay: {}, handlers: [], ids: {}, n: 0 });
    for (const [k, v] of Object.entries(views)) H.views[k] = { ...blank(), ...v };
    const view = (r, rel) => (H.views[r + "::" + rel] ||= blank());
    const fire = (ev) => H.handlers.forEach((h) => h(ev));
    window.__finish = (id, patch = {}, error = "") => {
      const c = H.ids[id];
      const v = view(c.root, c.rel);
      v.running = v.running.filter((x) => x.id !== id);
      if (patch.ask) v.asks = [patch.ask, ...v.asks];
      if (patch.summary) v.summary = patch.summary;
      if (patch.caveats) v.caveats = patch.caveats;
      fire({ id, root: c.root, rel: c.rel, action: c.action, error });
    };
    // A done event for a call the UI never started (another doc or project).
    window.__fireRaw = (ev) => fire(ev);
    window.runtime = window.runtime || {};
    window.runtime.BrowserOpenURL = () => {};
    window.runtime.EventsOnMultiple = (name, cb) => {
      if (name !== "dochelper:done") return () => {};
      H.handlers.push(cb);
      return () => { H.handlers = H.handlers.filter((h) => h !== cb); };
    };
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProjects: async () => [{ folder: root, label: "proj", lastModelID: "claude-opus-4-8", lastOpened: 9, openCount: 1, pinned: false, missing: false }],
      ListSessions: async () => [],
      Config: async () => catalog.map((m) => ({ id: m.id, label: m.label, routed: m.routed, ready: true })),
      Models: async () => catalog.map((m) => ({ ...m })),
      ListProjectDocs: async () => ({
        entries: Object.keys(files).map((rel, i) => ({ rel, modTime: 1000 - i, size: 10, type: "guide" })),
        truncated: false, root,
      }),
      RenderProjectDoc: async (r, rel) => ({ html: files[rel].html, css: "", kind: "markdown", lang: "", links: [] }),
      DocHelperState: async (r, rel) => {
        H.stateCalls.push([r, rel]);
        const ms = H.delay[rel] ?? 0;
        if (ms) await new Promise((res) => setTimeout(res, ms));
        return JSON.parse(JSON.stringify(view(r, rel)));
      },
      DocHelperRun: async (r, rel, action, modelID, question) => {
        H.runs.push([r, rel, action, modelID, question]);
        if (H.runDelay) await new Promise((res) => setTimeout(res, H.runDelay));
        if (H.runError) return Promise.reject(H.runError);
        // Go clears the error it kept for this doc/action when a run starts.
        if (view(r, rel).errors) view(r, rel).errors[action] = "";
        const id = "h" + ++H.n;
        H.ids[id] = { root: r, rel, action };
        view(r, rel).running.push({ id, action, question, modelId: modelID, started: Date.now() });
        return id;
      },
      DocHelperCancel: async (id) => {
        H.cancels.push(id);
        if (H.ids[id]) window.__finish(id, {}, "Cancelled");
      },
    });
    // Running calls seeded into a view must be cancellable/finishable too.
    for (const [k, v] of Object.entries(H.views)) {
      const [r, rel] = k.split("::");
      for (const c of v.running) H.ids[c.id] = { root: r, rel, action: c.action };
    }
  }, { root: ROOT, files: FILES, catalog: opts.catalog ?? CATALOG, views: opts.views ?? {}, prefs: opts.prefs ?? null });
}

async function open(page, rel = "notes.md") {
  await page.goto("/?nointro");
  await page.waitForFunction(() => typeof window.__openDoc === "function");
  await page.evaluate(([r, rl]) => window.__openDoc(r, rl), [ROOT, rel]);
  await expect(page.getByTestId("helper")).toBeVisible();
}

const H = (page) => page.evaluate(() => {
  const h = window.__helper;
  return { runs: h.runs, cancels: h.cancels, stateCalls: h.stateCalls };
});

const rec = (action, result, extra = {}) => ({
  action, modelId: "claude-haiku-5-5", modelLabel: "Haiku 5.5", docHash: "h1",
  created: Date.now(), result, ...extra,
});

test("summary click shows spinner then result with model stamp", async ({ page }) => {
  await stub(page);
  await open(page);
  // Opening a doc reads saved state only — never a model call.
  await expect.poll(async () => (await H(page)).stateCalls).toContainEqual([ROOT, "notes.md"]);
  expect((await H(page)).runs).toEqual([]);
  await expect(page.getByTestId("helper-model")).toHaveValue("claude-haiku-5-5");

  await page.getByTestId("helper-summary-run").click();
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  await expect(page.getByTestId("helper-summary-run")).toBeDisabled();
  expect((await H(page)).runs).toEqual([[ROOT, "notes.md", "summary", "claude-haiku-5-5", ""]]);

  await page.evaluate((r) => window.__finish("h1", { summary: r }),
    rec("summary", { gist: "The gist <b>here</b>.", points: ["first point", "second point"] }));
  await expect(page.getByTestId("helper-summary-spinner")).toHaveCount(0);
  const s = page.getByTestId("helper-summary");
  await expect(s).toContainText("Haiku 5.5 · just now");
  // Model output is plain text, never markup.
  await expect(s).toContainText("The gist <b>here</b>.");
  await expect(s).toContainText("second point");
  await expect(page.getByTestId("helper-summary-run")).toBeEnabled();
});

test("caveats render kinds", async ({ page }) => {
  await stub(page, { views: { [ROOT + "::notes.md"]: { caveats: rec("caveats", { items: [
    { kind: "open", text: "quit-hang cause unknown", where: "Quit hang" },
    { kind: "risk", text: "sessions may be lost" },
    { kind: "contradiction", text: "two limits stated" },
  ] }) } } });
  await open(page);
  const c = page.getByTestId("helper-caveats");
  await expect(c).toContainText("OPEN");
  await expect(c).toContainText("quit-hang cause unknown");
  await expect(c).toContainText("Quit hang");
  await expect(c).toContainText("RISK");
  await expect(c).toContainText("CONTRADICTION");
  await expect(c).toContainText("Haiku 5.5");
});

test("ask requires text and lists newest first", async ({ page }) => {
  await stub(page, { views: { [ROOT + "::notes.md"]: { asks: [
    rec("ask", { answer: "older answer" }, { question: "older question?", created: Date.now() - 3 * 3600 * 1000 }),
  ] } } });
  await open(page);
  await page.getByTestId("helper-ask-run").click();
  await expect(page.getByTestId("helper-ask-error")).toHaveText("Type a question first");
  expect((await H(page)).runs).toEqual([]);

  await page.getByTestId("helper-ask-input").fill("newer question?");
  await page.getByTestId("helper-ask-run").click();
  await expect(page.getByTestId("helper-ask-spinner")).toBeVisible();
  await expect(page.getByTestId("helper-ask-error")).toHaveCount(0);
  expect((await H(page)).runs).toEqual([[ROOT, "notes.md", "ask", "claude-haiku-5-5", "newer question?"]]);

  await page.evaluate((r) => window.__finish("h1", { ask: r }),
    rec("ask", { answer: "newer answer", quotes: ["a quoted line"] }, { question: "newer question?" }));
  await expect(page.getByTestId("helper-ask-spinner")).toHaveCount(0);
  const items = page.getByTestId("helper-asks").locator("li");
  await expect(items).toHaveCount(2);
  await expect(items.nth(0)).toContainText("newer question?");
  await expect(items.nth(0)).toContainText("newer answer");
  await expect(items.nth(0)).toContainText("a quoted line");
  await expect(items.nth(1)).toContainText("older question?");
  await expect(items.nth(1)).toContainText("3h ago");
});

test("cancel stops spinner", async ({ page }) => {
  // A call already running when the doc is (re)opened shows its spinner.
  await stub(page, { views: { [ROOT + "::notes.md"]: {
    running: [{ id: "r1", action: "summary", question: "", modelId: "claude-haiku-5-5", started: Date.now() }],
  } } });
  await open(page);
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  await expect(page.getByTestId("helper-summary-run")).toBeDisabled();
  await page.getByTestId("helper-summary-cancel").click();
  await expect(page.getByTestId("helper-summary-spinner")).toHaveCount(0);
  expect((await H(page)).cancels).toEqual(["r1"]);
  // A user cancel is a quiet stop, not a red error.
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
  await expect(page.getByTestId("helper-summary-run")).toBeEnabled();
});

test("a failed call shows its error inline in that section", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-caveats-run").click();
  await page.evaluate(() => window.__finish("h1", {}, "claude timed out after 90s"));
  await expect(page.getByTestId("helper-caveats-error")).toHaveText("claude timed out after 90s");
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
  // A refusal from Run lands in the same place.
  await page.evaluate(() => { window.__helper.runError = "3 helper calls running — wait or cancel one"; });
  await page.getByTestId("helper-summary-run").click();
  await expect(page.getByTestId("helper-summary-error")).toHaveText("3 helper calls running — wait or cancel one");
});

test("stale warning when hash differs", async ({ page }) => {
  await stub(page, { views: {
    [ROOT + "::notes.md"]: { currentHash: "h2", summary: rec("summary", { gist: "old gist", points: [] }) },
    [ROOT + "::other.md"]: { summary: rec("summary", { gist: "fresh gist", points: [] }) },
  } });
  await open(page);
  const stale = page.getByTestId("helper-summary").getByTestId("helper-stale");
  await expect(stale).toBeVisible();
  await stale.getByRole("button", { name: "Regenerate" }).click();
  await expect.poll(async () => (await H(page)).runs).toEqual([[ROOT, "notes.md", "summary", "claude-haiku-5-5", ""]]);

  await clickRow(page, "other.md");
  await expect(page.getByTestId("helper-summary")).toContainText("fresh gist");
  await expect(page.getByTestId("helper-stale")).toHaveCount(0);
});

test("helper result for another doc is not shown", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-summary-run").click();
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();

  await clickRow(page, "other.md");
  await expect.poll(async () => (await H(page)).stateCalls).toContainEqual([ROOT, "other.md"]);
  await expect(page.getByTestId("helper-summary-spinner")).toHaveCount(0);
  const before = (await H(page)).stateCalls.length;

  // notes.md's call finishes while other.md is shown: nothing renders, and
  // notes.md's state is not fetched.
  await page.evaluate((r) => window.__finish("h1", { summary: r }), rec("summary", { gist: "notes gist", points: [] }));
  // Same rel under another project: also not ours.
  await page.evaluate(() => window.__fireRaw({ id: "x", root: "/elsewhere", rel: "other.md", action: "summary", error: "boom" }));
  await page.waitForTimeout(150);
  await expect(page.getByTestId("helper-summary")).toHaveCount(0);
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
  expect((await H(page)).stateCalls.length).toBe(before);

  // Back on notes.md, the saved result is there.
  await clickRow(page, "notes.md");
  await expect(page.getByTestId("helper-summary")).toContainText("notes gist");
});

test("a slow state response for the previous doc is not painted over the new one", async ({ page }) => {
  await stub(page, { views: {
    [ROOT + "::notes.md"]: { summary: rec("summary", { gist: "notes gist", points: [] }) },
    [ROOT + "::other.md"]: { summary: rec("summary", { gist: "other gist", points: [] }) },
  } });
  await open(page, "other.md");
  await expect(page.getByTestId("helper-summary")).toContainText("other gist");
  await page.evaluate(() => { window.__helper.delay["notes.md"] = 600; });
  await clickRow(page, "notes.md");
  await clickRow(page, "other.md");
  await expect(page.getByTestId("helper-summary")).toContainText("other gist");
  await page.waitForTimeout(800);
  await expect(page.getByTestId("helper-summary")).toContainText("other gist");
});

test("too-large doc disables actions with message", async ({ page }) => {
  await stub(page, { views: { [ROOT + "::notes.md"]: { tooLarge: true, sizeKB: 312 } } });
  await open(page);
  await expect(page.getByTestId("helper")).toContainText("Too large for the helper (312 KB, limit 200 KB)");
  await expect(page.getByTestId("helper-summary-run")).toBeDisabled();
  await expect(page.getByTestId("helper-caveats-run")).toBeDisabled();
  await expect(page.getByTestId("helper-ask-run")).toBeDisabled();
});

test("removed saved model shows note and falls back", async ({ page }) => {
  await stub(page, { prefs: { docHelperModel: "claude-gone-1" } });
  await open(page);
  await expect(page.getByTestId("helper-model")).toHaveValue("claude-haiku-5-5");
  await expect(page.getByTestId("helper-model-note")).toHaveText("Saved model no longer configured");
  await page.getByTestId("helper-summary-run").click();
  await expect.poll(async () => (await H(page)).runs).toEqual([[ROOT, "notes.md", "summary", "claude-haiku-5-5", ""]]);
});

test("no configured models disables actions", async ({ page }) => {
  await stub(page, { catalog: [] });
  await open(page);
  await expect(page.getByTestId("helper-model-note")).toHaveText("Add a model in Settings");
  await expect(page.getByTestId("helper-summary-run")).toBeDisabled();
  await expect(page.getByTestId("helper-ask-run")).toBeDisabled();
});

test("picker remembers choice across reload", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-provider").selectOption("ollama-cloud");
  await expect(page.getByTestId("helper-model")).toHaveValue("glm-5");
  await expect(page.getByTestId("helper-model").locator("option")).toHaveCount(1);
  await page.getByTestId("helper-provider").selectOption("anthropic");
  await page.getByTestId("helper-model").selectOption("claude-opus-4-8");
  await page.reload();
  await page.waitForFunction(() => typeof window.__openDoc === "function");
  await page.evaluate(([r, rl]) => window.__openDoc(r, rl), [ROOT, "notes.md"]);
  await expect(page.getByTestId("helper-provider")).toHaveValue("anthropic");
  await expect(page.getByTestId("helper-model")).toHaveValue("claude-opus-4-8");
  await expect(page.getByTestId("helper-model-note")).toHaveCount(0);
});

test("helper toggle collapses the column and is remembered", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-toggle").click();
  await expect(page.getByTestId("helper")).toHaveCount(0);
  await page.reload();
  await page.waitForFunction(() => typeof window.__openDoc === "function");
  await page.evaluate(([r, rl]) => window.__openDoc(r, rl), [ROOT, "notes.md"]);
  await expect(page.getByTestId("docs-frame")).toBeVisible();
  await expect(page.getByTestId("helper")).toHaveCount(0);
  await page.getByTestId("helper-toggle").click();
  await expect(page.getByTestId("helper")).toBeVisible();
});

test("a done event with the id of a call shown running re-fetches even under another rel", async ({ page }) => {
  await stub(page, { views: { [ROOT + "::notes.md"]: {
    running: [{ id: "X", action: "summary", question: "", modelId: "claude-haiku-5-5", started: Date.now() }],
  } } });
  await open(page);
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  const before = (await H(page)).stateCalls.length;
  // Go finished the call under another spelling of the same file.
  await page.evaluate((root) => {
    window.__helper.views[root + "::notes.md"].running = [];
    window.__fireRaw({ id: "X", root, rel: "./notes.md", action: "summary", error: "boom" });
  }, ROOT);
  await expect(page.getByTestId("helper-summary-spinner")).toHaveCount(0);
  expect((await H(page)).stateCalls.length).toBe(before + 1);
  expect((await H(page)).stateCalls.at(-1)).toEqual([ROOT, "notes.md"]);
  // The other doc's payload is never rendered here.
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
});

test("two rapid Summary clicks start exactly one call", async ({ page }) => {
  await stub(page);
  await open(page);
  await expect(page.getByTestId("helper-summary-run")).toBeEnabled();
  await page.evaluate(() => {
    const b = document.querySelector('[data-testid="helper-summary-run"]');
    b.click(); b.click();
  });
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  await page.waitForTimeout(150);
  expect((await H(page)).runs.length).toBe(1);
});

test("a hidden helper is unsubscribed and fetches nothing on a done event", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-summary-run").click();
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  await page.getByTestId("helper-toggle").click();
  await expect(page.getByTestId("helper")).toHaveCount(0);
  const before = (await H(page)).stateCalls.length;
  await page.evaluate(() => window.__finish("h1", {}, ""));
  await page.waitForTimeout(150);
  expect((await H(page)).stateCalls.length).toBe(before);
  expect(await page.evaluate(() => window.__helper.handlers.length)).toBe(0);
});

test("typing clears the empty-question message; the spinner is a status", async ({ page }) => {
  await stub(page);
  await open(page);
  await page.getByTestId("helper-ask-run").click();
  await expect(page.getByTestId("helper-ask-error")).toHaveText("Type a question first");
  await page.getByTestId("helper-ask-input").pressSequentially("w");
  await expect(page.getByTestId("helper-ask-error")).toHaveCount(0);
  await page.getByTestId("helper-ask-run").click();
  await expect(page.getByTestId("helper-ask-spinner")).toHaveAttribute("role", "status");
  await expect(page.getByTestId("helper-ask-spinner")).toHaveAttribute("aria-label", "Running");
});

// Go keeps the last error per doc/action until the next run of that action
// (view.errors). A call that failed while you were on another doc shows its
// error when you return; starting a run hides it at once.
test("an error Go kept from an earlier call shows on open and goes on run", async ({ page }) => {
  await stub(page, { views: { [ROOT + "::notes.md"]: { errors: { summary: "claude timed out after 90s" } } } });
  await open(page, "notes.md");
  await expect(page.getByTestId("helper-summary-error")).toHaveText("claude timed out after 90s");
  await expect(page.getByTestId("helper-caveats-error")).toHaveCount(0);
  await expect(page.getByTestId("helper-ask-error")).toHaveCount(0);
  await page.evaluate(() => { window.__helper.runDelay = 1500; });
  await page.getByTestId("helper-summary-run").click();
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0, { timeout: 500 });
  await expect(page.getByTestId("helper-summary-spinner")).toBeVisible();
  await expect.poll(async () => (await H(page)).runs.length).toBe(1);
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
});

test("another doc without kept errors shows none", async ({ page }) => {
  await stub(page, { views: {
    [ROOT + "::notes.md"]: { errors: { summary: "kept summary error", caveats: "kept caveats error", ask: "kept ask error" } },
    [ROOT + "::other.md"]: { errors: {} },
  } });
  await open(page, "notes.md");
  await expect(page.getByTestId("helper-caveats-error")).toHaveText("kept caveats error");
  await expect(page.getByTestId("helper-ask-error")).toHaveText("kept ask error");
  await page.evaluate((r) => window.__openDoc(r, "other.md"), ROOT);
  await expect.poll(async () => (await H(page)).stateCalls).toContainEqual([ROOT, "other.md"]);
  await expect(page.getByTestId("helper-summary-error")).toHaveCount(0);
  await expect(page.getByTestId("helper-caveats-error")).toHaveCount(0);
  await expect(page.getByTestId("helper-ask-error")).toHaveCount(0);
});
