import { test, expect } from "@playwright/test";

// Phase D Task 15: Capabilities → Local models.
const ROWS = [
  { id: "local-eyes:4b", label: "eyes:4b", provider: "ollama-local", routed: true, localRoles: ["helper"], localChecked: true, numCtx: 8192, localSize: 3350272403, localSource: "library:eyes:4b" },
  { id: "local-talk:8b", label: "talk:8b", provider: "ollama-local", routed: true, localRoles: [], localChecked: true, localFail: "no tool calls", numCtx: 65536, localSize: 5_000_000_000, localSource: "library:talk:8b" },
  { id: "local-mine:1b", label: "mine:1b", provider: "ollama-local", routed: true, localRoles: [], localChecked: false, numCtx: 65536, localSize: 0 },
  { id: "local-gone:2b", label: "gone:2b", provider: "ollama-local", routed: true, localRoles: ["session"], localChecked: true, missing: true, numCtx: 65536, localSize: 2e9, localSource: "library:gone:2b" },
];

async function boot(page) {
  await page.addInitScript((rows) => {
    window.__calls = [];
    window.__rows = rows;
    window.__handlers = {};
    window.runtime = Object.assign(window.runtime || {}, {
      EventsOnMultiple: (name, cb) => { (window.__handlers[name] ||= []).push(cb); return () => {}; },
      EventsOff: () => {}, EventsEmit: () => {},
    });
    window.__emit = (name, data) => (window.__handlers[name] || []).forEach((cb) => cb(data));
    const rec = (n, a) => window.__calls.push([n, ...a]);
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      Models: async () => window.__rows, Config: async () => [], ListSessions: async () => [], ListProjects: async () => [],
      ListProfiles: async () => [], HelperStatus: async () => [{ name: "Local models", state: "ready", detail: "Uses eyes:4b on this Mac." }],
      QualifyLocalModel: async (id) => { rec("QualifyLocalModel", [id]); if (window.__hang) return new Promise(() => {}); return { roles: ["session"], fail: "", offerRemove: false }; },
      RemoveLocalModel: async (id, force) => {
        rec("RemoveLocalModel", [id, force]);
        if (id === "local-eyes:4b" && !force) return { needsConfirm: true, profiles: ["Private (this Mac)"] };
        if (id === "local-talk:8b" && window.__inUse) return { inUse: 1, error: "talk:8b is in use by 1 session(s)" };
        window.__rows = window.__rows.filter((r) => r.id !== id);
        return { removed: true, freed: 5_000_000_000 };
      },
      CheckLocalModelUpdate: async (id) => { rec("CheckLocalModelUpdate", [id]); if (window.__hang) return new Promise(() => {}); return { available: id === "local-eyes:4b", unknown: id === "local-talk:8b", size: 3400000000, token: "tok-" + id }; },
      InstallLocalModel: async (tok, ctx) => rec("InstallLocalModel", [tok, ctx]),
      UpdateLocalModel: async (tok, ctx) => rec("UpdateLocalModel", [tok, ctx]),
      DiscoverLocalModels: async () => { rec("DiscoverLocalModels", []); if (window.__hang) return new Promise(() => {}); return []; },
      LocalLastResult: async () => window.__last || { kind: "", model: "", ok: false, message: "", at: 0 },
    });
  }, ROWS);
  await page.goto("/?nointro");
  await page.getByTestId("open-capabilities").click();
}

const row = (page, id) => page.getByTestId("local-row-" + id);

test("rows show size, roles, context and state", async ({ page }) => {
  await boot(page);
  await expect(row(page, "local-eyes:4b")).toContainText("3.4 GB");
  await expect(row(page, "local-eyes:4b")).toContainText("Image helper");
  await expect(row(page, "local-eyes:4b")).toContainText("8,192");
  await expect(row(page, "local-talk:8b")).toContainText("Can't be used yet: It can't run sessions: it didn't use a tool when asked to.");
  await expect(row(page, "local-mine:1b")).toContainText("Not checked yet");
  await expect(row(page, "local-gone:2b")).toContainText("Not on this Mac any more");
});

test("Test runs the check and shows the result", async ({ page }) => {
  await boot(page);
  await row(page, "local-mine:1b").getByTestId("local-test").click();
  await expect.poll(() => page.evaluate(() => window.__calls.map((c) => c.join(":")))).toContain("QualifyLocalModel:local-mine:1b");
});

test("Remove asks first when a profile uses the model, and says what it frees", async ({ page }) => {
  await boot(page);
  await row(page, "local-eyes:4b").getByTestId("local-remove").click();
  await expect(row(page, "local-eyes:4b").getByTestId("local-remove-ask")).toContainText("Remove eyes:4b? This frees 3.4 GB.");
  await row(page, "local-eyes:4b").getByTestId("local-remove-yes").click();
  await expect(row(page, "local-eyes:4b")).toContainText("Private (this Mac)");
  await row(page, "local-eyes:4b").getByTestId("local-remove-confirm").click();
  await expect(row(page, "local-eyes:4b")).toHaveCount(0);
  const calls = await page.evaluate(() => window.__calls.filter((c) => c[0] === "RemoveLocalModel"));
  expect(calls).toEqual([["RemoveLocalModel", "local-eyes:4b", false], ["RemoveLocalModel", "local-eyes:4b", true]]);
});

test("Remove refuses while a session uses the model", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__inUse = true; });
  await row(page, "local-talk:8b").getByTestId("local-remove").click();
  await row(page, "local-talk:8b").getByTestId("local-remove-yes").click();
  await expect(row(page, "local-talk:8b")).toContainText("in use by 1 session");
});

test("Check for update offers the re-pull with its size; Reinstall for a missing model", async ({ page }) => {
  await boot(page);
  await row(page, "local-eyes:4b").getByTestId("local-check-update").click();
  await expect(row(page, "local-eyes:4b").getByTestId("local-update")).toHaveText("Update (3.4 GB)");
  await row(page, "local-eyes:4b").getByTestId("local-update").click();
  await row(page, "local-gone:2b").getByTestId("local-reinstall").click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "UpdateLocalModel"))).toEqual([
    ["UpdateLocalModel", "tok-local-eyes:4b", 8192], ["UpdateLocalModel", "tok-local-gone:2b", 65536]]);
});

test("Find models on this Mac runs Discover", async ({ page }) => {
  await boot(page);
  await page.getByTestId("local-discover").click();
  await expect.poll(() => page.evaluate(() => window.__calls.map((c) => c[0]))).toContain("DiscoverLocalModels");
});

test("the Models drawer points local models to Capabilities", async ({ page }) => {
  await page.addInitScript(() => {
    window.go = { main: { App: {
      ListProviders: async () => [{ type: "ollama-local", defined: true, active: true, apiBase: "", region: "", modelCnt: 0 }],
      KeyStatus: async () => [], Models: async () => [], Config: async () => [], ListSessions: async () => [], ListProjects: async () => [],
      ListProfiles: async () => [], HelperStatus: async () => [],
    } } };
  });
  await page.goto("/?nointro");
  await page.getByTestId("open-models").click();
  await expect(page.getByTestId("models-local-hint")).toBeVisible();
  await expect(page.getByTestId("discover-ollama-local")).toHaveCount(0);
  await page.getByTestId("models-open-local").click();
  await expect(page.getByTestId("local-discover")).toBeVisible();
});

test("an update shows its progress and the new check in Manage", async ({ page }) => {
  await boot(page);
  await row(page, "local-eyes:4b").getByTestId("local-check-update").click();
  await row(page, "local-eyes:4b").getByTestId("local-update").click();
  await page.evaluate(() => window.__emit("local-model:progress", { done: 1.7e9, total: 3.4e9, eta: 20e9 }));
  await expect(page.getByTestId("local-manage-progress")).toContainText("1.7 GB of 3.4 GB");
  await page.evaluate(() => window.__emit("local-model:updated", "local-eyes:4b"));
  await expect(row(page, "local-eyes:4b").getByTestId("local-row-busy")).toContainText("Checking what it can do");
  await page.evaluate(() => window.__emit("local-model:checked", { id: "local-eyes:4b", roles: ["helper"], fail: "" }));
  await expect(row(page, "local-eyes:4b")).toContainText("Tested again: ready for Image helper");
  // A failed update is reported here, by its own event.
  await row(page, "local-eyes:4b").getByTestId("local-update").click();
  await page.evaluate(() => window.__emit("local-model:error", "an add-window install failed"));
  await expect(page.getByTestId("local-manage-error")).toHaveCount(0);
  await page.evaluate(() => window.__emit("local-model:update-error", "pull model manifest: file does not exist"));
  await expect(page.getByTestId("local-manage-error")).toContainText("file does not exist");
});

test("a model Ollama verified itself offers a fresh download instead of a comparison", async ({ page }) => {
  await boot(page);
  await row(page, "local-talk:8b").getByTestId("local-check-update").click();
  await expect(row(page, "local-talk:8b")).toContainText("Ollama checked this model itself");
  await expect(row(page, "local-talk:8b").getByTestId("local-redownload")).toHaveText("Download again (3.4 GB)");
});

// A failure whose window was closed (or never seen) stays readable here.
test("the last failed install is shown, with where the full log is", async ({ page }) => {
  await page.addInitScript(() => { window.__last = { kind: "install", model: "gemma3:4b", ok: false, message: "couldn't reach or start Ollama: refused", at: 1765800000 }; });
  await boot(page);
  const p = page.getByTestId("local-last-fail");
  await expect(p).toContainText("Last install of gemma3:4b failed: couldn't reach or start Ollama: refused");
  await expect(p).toContainText("local-models.log");
});

test("a successful last result shows nothing extra", async ({ page }) => {
  await page.addInitScript(() => { window.__last = { kind: "install", model: "gemma3:4b", ok: true, message: "downloaded", at: 1765800000 }; });
  await boot(page);
  await expect(row(page, "local-eyes:4b")).toBeVisible();
  await expect(page.getByTestId("local-last-fail")).toHaveCount(0);
});

test("a failure that arrives while the drawer is open appears", async ({ page }) => {
  await boot(page);
  await expect(page.getByTestId("local-last-fail")).toHaveCount(0);
  await page.evaluate(() => { window.__last = { kind: "install", model: "x:1b", ok: false, message: "boom", at: 1765800000 }; window.__emit("local-model:error", "boom"); });
  await expect(page.getByTestId("local-last-fail")).toContainText("Last install of x:1b failed: boom");
});

test("the Local models helper line jumps to the section", async ({ page }) => {
  await boot(page);
  await page.getByTestId("helper-local-models").getByRole("button").click();
  await expect(page.getByTestId("local-models-section")).toBeInViewport();
});

test("Test, Check for update and Find models show they're working", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__hang = true; });
  await row(page, "local-mine:1b").getByTestId("local-test").click();
  const b = row(page, "local-mine:1b").getByTestId("local-row-busy");
  await expect(b).toContainText("Checking what it can do");
  await page.evaluate(() => window.__emit("local-model:check-step", { id: "local-mine:1b", step: "tools", n: 1, of: 1 }));
  await expect(b).toContainText("Loading the model and checking tool calls");
  await row(page, "local-eyes:4b").getByTestId("local-check-update").click();
  await expect(row(page, "local-eyes:4b").getByTestId("local-row-busy")).toContainText("Checking for an update");
  await page.getByTestId("local-discover").click();
  await expect(page.getByTestId("local-discover-busy")).toContainText("Looking for models");
});

test("an install finished in the add window appears in the list", async ({ page }) => {
  await boot(page);
  await expect(row(page, "local-eyes:4b")).toBeVisible();
  await page.evaluate(() => { window.__rows = [...window.__rows, { id: "local-new:2b", label: "new:2b", provider: "ollama-local", routed: true, localRoles: [], localChecked: false, numCtx: 8192, localSize: 2e9 }]; window.__emit("local-model:done", "local-new:2b"); });
  await expect(row(page, "local-new:2b")).toBeVisible();
});
