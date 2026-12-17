import { test, expect } from "@playwright/test";

// Review 2026-12-15 (features, UI/UX): every reason Install can't run sits
// next to it; sizes say what they're good for; the window can be hidden
// while it works; a failed test says what to do; focus stays in the window.
const FIT = (ctx, tok) => {
  const t = window.__fits?.[tok];
  if (t) return { ...t, ctx };
  return {
    known: true, platform: "ok", budget: 30e9, diskOk: true, diskNeed: 7e9, diskFree: 88e9,
    need: 8e9, fits: true, size: 3350272403, vision: true, defaultSession: 65536, defaultHelper: 8192, token: tok, ctx,
    contexts: [8192, 65536].map((t) => ({ tokens: t, need: 6e9 + t * 90000, fits: true })),
  };
};

async function boot(page, init = () => {}) {
  await page.addInitScript(init);
  await page.addInitScript((fitSrc) => {
    window.__fit = eval(fitSrc);
    window.__calls = [];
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
      ListProviders: async () => [{ type: "ollama-local", defined: true, active: true, apiBase: "", region: "", modelCnt: 0 }],
      KeyStatus: async () => [], Models: async () => window.__rows || [], Config: async () => [], ListSessions: async () => [], ListProjects: async () => [],
      ListProfiles: async () => [], HelperStatus: async () => [], LocalLastResult: async () => ({ ok: true, at: 0 }),
      LocalOllamaState: async () => ({ found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: [] }),
      LocalCandidates: async (source, q) => {
        rec("LocalCandidates", [source, q]);
        return [{ token: "t-a", name: "a:4b", size: 3350272403, vision: true }, { token: "t-b", name: "b:4b", size: 2e9, vision: true }];
      },
      LocalFit: async (tok, ctx) => {
        rec("LocalFit", [tok, ctx]);
        if (window.__fitErr) throw window.__fitErr;
        if (tok === window.__slow) await new Promise((r) => setTimeout(r, 400));
        return window.__fit(ctx, tok);
      },
      InstallLocalModel: async (tok, ctx) => rec("InstallLocalModel", [tok, ctx]),
      CancelLocalModel: async () => rec("CancelLocalModel", []),
      QualifyLocalModel: async (id) => { rec("QualifyLocalModel", [id]); return window.__qualify.shift(); },
      SetLocalModelContext: async (id, ctx) => rec("SetLocalModelContext", [id, ctx]),
      RemoveLocalModel: async (id, force) => { rec("RemoveLocalModel", [id, force]); return { removed: true }; },
      DiscoverLocalModels: async () => [],
    });
  }, FIT.toString());
  await page.goto("/?nointro");
  await page.getByTestId("open-providers").click();
  await page.getByTestId("local-add-btn").click();
}
const modal = (page) => page.getByTestId("local-add");
const calls = (page, n) => page.evaluate((n) => window.__calls.filter((c) => c[0] === n).map((c) => c.slice(1)), n);

test("a model too big for this Mac says so next to Install", async ({ page }) => {
  await boot(page, () => { window.__fits = { "t-a": { known: true, platform: "ok", diskOk: true, fits: false, size: 3e9, vision: true, defaultSession: 0, defaultHelper: 0, contexts: [{ tokens: 8192, need: 40e9, fits: false }] } }; });
  await modal(page).getByTestId("local-cand-a:4b").click();
  await expect(modal(page).getByTestId("local-install-blocked")).toContainText("Too big for this Mac's memory");
  await expect(modal(page).getByTestId("local-install-model")).toBeDisabled();
});

test("sizes say what they're good for; a size good for nothing can't be installed", async ({ page }) => {
  await boot(page, () => { window.__fits = { "t-b": { known: true, platform: "ok", diskOk: true, fits: true, size: 2e9, vision: false, defaultSession: 0, defaultHelper: 8192,
    contexts: [{ tokens: 8192, need: 3e9, fits: true }] } }; });
  await modal(page).getByTestId("local-cand-a:4b").click();
  await expect(modal(page).getByTestId("local-ctx").locator("option")).toHaveText(["8,192 tokens · 6.7 GB · image helper only", "65,536 tokens · 11.9 GB · sessions"]);
  await modal(page).getByTestId("local-ctx").selectOption("8192");
  await expect(modal(page).getByTestId("local-helper-only")).toContainText("can only describe images");
  await modal(page).getByTestId("local-cand-b:4b").click();
  await expect(modal(page).getByTestId("local-install-blocked")).toContainText("can't be used for anything");
  await expect(modal(page).getByTestId("local-install-model")).toBeDisabled();
});

test("a details error sits next to Install with Try again", async ({ page }) => {
  await boot(page, () => { window.__fitErr = "read a:4b's manifest: timeout"; });
  await modal(page).getByTestId("local-cand-a:4b").click();
  await expect(modal(page).getByTestId("local-install-blocked")).toContainText("Couldn't read the model's details: read a:4b's manifest: timeout");
  await page.evaluate(() => { window.__fitErr = null; });
  await modal(page).getByTestId("local-fit-retry").click();
  await expect(modal(page).getByTestId("local-install-model")).toBeEnabled();
});

test("a slower details read for an earlier pick doesn't replace the newer one", async ({ page }) => {
  await boot(page, () => {
    window.__slow = "t-a";
    window.__fits = { "t-a": { known: true, platform: "ok", diskOk: true, fits: true, size: 9.9e9, vision: true, defaultSession: 65536, defaultHelper: 8192, contexts: [{ tokens: 65536, need: 1e9, fits: true }] } };
  });
  await modal(page).getByTestId("local-cand-a:4b").click();
  await modal(page).getByTestId("local-cand-b:4b").click();
  await page.waitForTimeout(900);
  await expect(modal(page).getByTestId("local-install-model")).toHaveText("Install (3.4 GB)");
});

test("an expired list is loaded again, with a note", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-cand-a:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:error", "this list has expired; search again"));
  await expect(modal(page).getByTestId("local-add-notice")).toContainText("loaded again");
  expect((await calls(page, "LocalCandidates")).length).toBe(2);
});

test("the window hides while it downloads, and shows its status elsewhere", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-cand-a:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:progress", { done: 1.7e9, total: 3.4e9 }));
  await page.keyboard.press("Escape");
  await expect(modal(page)).toHaveCount(0);
  await expect(page.getByTestId("local-add-hidden")).toContainText("Installing a:4b: 1.7 GB of 3.4 GB");
  await page.getByTestId("local-add-show").click();
  await expect(modal(page).getByTestId("local-pull-progress")).toContainText("1.7 GB of 3.4 GB");
});

test("a model set up too small for sessions offers more room and a new test", async ({ page }) => {
  await boot(page, () => { window.__qualify = [
    { roles: [], fail: "installed with 8192 tokens of context; sessions need 65536; didn't read the test image", offerRemove: true },
    { roles: ["session"], fail: "", offerRemove: false }]; });
  await modal(page).getByTestId("local-cand-a:4b").click();
  await modal(page).getByTestId("local-ctx").selectOption("8192");
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:done", "local-a:4b"));
  await expect(modal(page).getByTestId("local-fail")).toContainText("it's set up with room for 8,192 tokens, and sessions need 65,536");
  await expect(modal(page).getByTestId("local-fail")).toContainText("It can't describe images");
  await modal(page).getByTestId("local-grow").click();
  await expect(modal(page).getByTestId("local-roles")).toContainText("Sessions");
  expect(await calls(page, "SetLocalModelContext")).toEqual([["local-a:4b", 65536]]);
  expect((await calls(page, "QualifyLocalModel")).length).toBe(2);
});

test("focus starts in the window, stays there, and Escape works after a phase change", async ({ page }) => {
  await boot(page);
  await expect.poll(() => page.evaluate(() => !!document.activeElement?.closest('[data-testid="local-add"]'))).toBe(true);
  for (let i = 0; i < 12; i++) await page.keyboard.press("Tab");
  expect(await page.evaluate(() => !!document.activeElement?.closest('[data-testid="local-add"]'))).toBe(true);
  await modal(page).getByTestId("local-cand-a:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await expect(modal(page).getByTestId("local-add-hide")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(modal(page)).toHaveCount(0);
});

test("the Models drawer's button lands on Models on this Mac", async ({ page }) => {
  await boot(page);
  await page.keyboard.press("Escape");
  await expect(modal(page)).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("drawer-providers")).toHaveCount(0);
  await page.getByTestId("open-models").click();
  await page.getByTestId("models-open-local").click();
  await expect(page.getByTestId("local-models-section")).toBeInViewport();
});
