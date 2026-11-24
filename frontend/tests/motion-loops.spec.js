import { test, expect } from "@playwright/test";

// Settings → Companion → What plays per state (spec 2026-11-21 §4.1; strip
// layout owner 2026-11-23): one tile per state, the chosen one's detail below.

const PACK = {
  schema: 1, name: "Nova", author: "t", license: "t",
  canvas: { w: 480, h: 864, scale: 2, anchor: "top-center" },
  alpha: false,
  slots: {
    idle: [{ id: "fx-idle", file: "idle.png", weight: 1 }],
    awaiting: [{ id: "fx-await", file: "await.png", weight: 1 }],
    done: [{ id: "lw-p", file: "loop-done.png", weight: 1 }],
  },
  loops: {
    blend: "oval",
    slots: {
      done: { motion: "loop-done.webp", poster: "loop-done.png", motionId: "lw-m", posterId: "lw-p",
              seconds: 2.4, seam: "ok", hasSource: true },
    },
  },
  warnings: [],
};

async function openSection(page, { pack = PACK, tools = { ok: true, missing: [], hint: "" } } = {}) {
  await page.goto("/?nointro");
  await page.evaluate(({ pack, tools }) => {
    window.__calls = [];
    const rec = (name, ret) => (...args) => { window.__calls.push([name, ...args]); return Promise.resolve(ret); };
    window.go = { main: { App: {
      LoopToolsStatus: rec("LoopToolsStatus", tools),
      SetLoopBlend: rec("SetLoopBlend", { ...pack, loops: { ...pack.loops, blend: "none" } }),
      RemoveLoop: rec("RemoveLoop", { ...pack, loops: { ...pack.loops, slots: {} } }),
      PickLoopClip: rec("PickLoopClip", ""),
    } } };
    window.__app.companionCfg.kind = "panel";
    window.__app.companionPack = pack;
  }, { pack, tools });
  await page.getByTestId("open-settings").click();
  await page.getByTestId("settings-tab-companion").click();
  await expect(page.getByTestId("motion-loops")).toBeVisible();
}

test("one tile per state, in order; the first loop is shown", async ({ page }) => {
  await openSection(page);
  const tiles = page.locator("[data-testid^='loops-tile-']");
  await expect(tiles).toHaveCount(6);
  const ids = await tiles.evaluateAll((els) => els.map((e) => e.dataset.testid));
  expect(ids).toEqual(["idle", "working", "awaiting", "done", "error", "bored"].map((s) => "loops-tile-" + s));
  await expect(page.getByTestId("loops-tile-done")).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator("[data-testid^='loops-row-']")).toHaveCount(1);
});

test("a filled row shows length, seam rating, Edit and Remove", async ({ page }) => {
  await openSection(page);
  const row = page.getByTestId("loops-row-done");
  await expect(row).toContainText("2.4 s");
  await expect(row).toContainText("OK");
  await expect(page.getByTestId("loops-edit-done")).toBeEnabled();
  await expect(page.getByTestId("loops-remove-done")).toBeVisible();
});

test("empty rows say what shows instead", async ({ page }) => {
  await openSection(page);
  await page.getByTestId("loops-tile-awaiting").click();
  await expect(page.getByTestId("loops-row-awaiting")).toContainText("No loop — shows the still image");
  await page.getByTestId("loops-tile-working").click();
  await expect(page.getByTestId("loops-row-working")).toContainText("No loop — shows idle");
  await expect(page.getByTestId("loops-add-working")).toHaveText("Add loop…");
});

test("Edit is disabled when the source clip is not in the pack", async ({ page }) => {
  const pack = structuredClone(PACK);
  pack.loops.slots.done.hasSource = false;
  await openSection(page, { pack });
  const edit = page.getByTestId("loops-edit-done");
  await expect(edit).toBeDisabled();
  await expect(edit).toHaveAttribute("title", "The source clip isn't in this pack");
});

test("the blend toggle sets the pack's blend", async ({ page }) => {
  await openSection(page);
  const blend = page.getByTestId("loops-blend");
  await expect(blend).toBeChecked();
  await blend.click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "SetLoopBlend"))).toEqual([["SetLoopBlend", "none"]]);
  await expect(blend).not.toBeChecked();
});

test("Remove asks first, then removes", async ({ page }) => {
  await openSection(page);
  await page.getByTestId("loops-remove-done").click();
  const row = page.getByTestId("loops-row-done");
  await expect(row).toContainText("Remove the done loop and its source clip?");
  expect(await page.evaluate(() => window.__calls.filter((c) => c[0] === "RemoveLoop"))).toEqual([]);
  await page.getByTestId("loops-remove-keep-done").click();
  await expect(row).toContainText("2.4 s");
  await page.getByTestId("loops-remove-done").click();
  await page.getByTestId("loops-remove-yes-done").click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "RemoveLoop"))).toEqual([["RemoveLoop", "done"]]);
  await expect(row).toContainText("No loop");
});

test("missing tools: a banner names them and Add is disabled", async ({ page }) => {
  await openSection(page, { tools: { ok: false, missing: ["webp"], hint: "brew install webp" } });
  await expect(page.getByTestId("loops-tools-missing"))
    .toHaveText("Making loops needs webp. Install with: brew install webp");
  await expect(page.getByTestId("loops-edit-done")).toBeDisabled();
  await expect(page.getByTestId("loops-row-done")).toContainText("2.4 s"); // detail still shown
  await page.getByTestId("loops-tile-working").click();
  await expect(page.getByTestId("loops-add-working")).toBeDisabled();
});

test("the section is locked while the pack is being generated", async ({ page }) => {
  await openSection(page);
  await page.evaluate(() => { window.__packgen.run = { name: "Nova", status: "running", saved: false, hasArt: true }; });
  await expect(page.getByTestId("motion-loops")).toContainText("Pack is being generated");
  await page.getByTestId("loops-tile-working").click();
  await expect(page.getByTestId("loops-add-working")).toBeDisabled();
  await expect(page.getByTestId("loops-blend")).toBeDisabled();
});
