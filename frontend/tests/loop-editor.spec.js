import { test, expect } from "@playwright/test";

// The loop editor modal (spec 2026-11-21 §4.2), driven with stubbed bindings.

const CLIP = {
  slot: "working",
  info: { w: 1072, h: 1928, srcFps: 24, fps: 24, frames: 121, seconds: 5.04 },
  candidates: [
    { in: 17, out: 74, inS: 0.7083, outS: 3.0833, rating: "ok", score: { global: 2.5, block: 9, motion: 1 } },
    { in: 53, out: 114, inS: 2.2083, outS: 4.75, rating: "visible", score: { global: 3.4, block: 12, motion: 1 } },
    { in: 5, out: 60, inS: 0.2083, outS: 2.5, rating: "visible", score: { global: 3.9, block: 14, motion: 2 } },
  ],
  filmstrip: Array.from({ length: 24 }, () => "data:image/gif;base64,R0lGODlhAQABAAAAACw="),
  settings: { in: 17, out: 74, crossfade: 5, pingPong: false, zoom: 1, posX: 0.5, posY: 0.5, speed: 1 },
};

const PREVIEW = { id: "pv1", bytes: 1048576, frames: 57, w: 240, h: 432, fps: 24, seconds: 2.4, overBudget: false };

async function openEditor(page) {
  await page.goto("/?nointro");
  await page.evaluate(({ clip, preview }) => {
    window.__calls = [];
    let n = 0;
    const rec = (name, ret) => (...args) => {
      window.__calls.push([name, ...args.map((a) => JSON.parse(JSON.stringify(a)))]);
      return Promise.resolve(typeof ret === "function" ? ret(...args) : ret);
    };
    window.go = { main: { App: {
      RateLoopWindow: rec("RateLoopWindow", (i, o) => ({ in: i, out: o, inS: i / 24, outS: o / 24, rating: "visible", score: {} })),
      RenderLoopPreview: rec("RenderLoopPreview", () => ({ ...preview, id: "pv" + ++n })),
      RenderSeamPreview: rec("RenderSeamPreview", { ...preview, id: "seam", seconds: 0.3 }),
      SaveLoop: rec("SaveLoop", window.__app.companionPack),
      CloseLoopEditor: rec("CloseLoopEditor", undefined),
      LoopToolsStatus: rec("LoopToolsStatus", { ok: true, missing: [], hint: "" }),
    } } };
    window.__app.companionCfg.kind = "panel";
    window.__app.companionPack = {
      schema: 1, name: "Nova", canvas: { w: 480, h: 864, scale: 2 }, alpha: false,
      slots: { idle: [{ id: "fx-idle", file: "idle.png" }] }, loops: { blend: "oval", slots: {} }, warnings: [],
    };
    window.__loops.editor = { slot: clip.slot, clip };
  }, { clip: CLIP, preview: PREVIEW });
  await expect(page.getByTestId("loop-editor")).toBeVisible();
}

const callsOf = (page, name) => page.evaluate((n) => window.__calls.filter((c) => c[0] === n), name);

test("opens with three candidates, #1 selected, and renders a preview", async ({ page }) => {
  await openEditor(page);
  await expect(page.getByTestId("loop-cand-1")).toHaveText("#1 0.71–3.08 s · OK");
  await expect(page.getByTestId("loop-cand-1")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("loop-cand-3")).toBeVisible();
  await expect(page.getByTestId("loop-preview")).toHaveAttribute("src", /\/media\/pack\/pv\d+/);
  await expect(page.getByTestId("loop-preview")).toHaveClass(/blend/);
  await expect(page.getByTestId("loop-output")).toHaveText("57 frames · 24 fps · 240×432 · 1.0 MB");
});

test("moving the out handle re-rates the seam", async ({ page }) => {
  await openEditor(page);
  await page.getByTestId("loop-handle-out").focus();
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => callsOf(page, "RateLoopWindow")).toEqual([["RateLoopWindow", 17, 75]]);
  await expect(page.getByTestId("loop-rating")).toHaveText("Visible");
  await expect(page.getByTestId("loop-cand-1")).toHaveAttribute("aria-pressed", "false");
});

test("control changes render one preview after the pause", async ({ page }) => {
  await openEditor(page);
  await expect.poll(async () => (await callsOf(page, "RenderLoopPreview")).length).toBe(1);
  await page.getByTestId("loop-crossfade").fill("3");
  await page.getByTestId("loop-crossfade").fill("8");
  await page.waitForTimeout(700);
  const renders = await callsOf(page, "RenderLoopPreview");
  expect(renders.length).toBe(2);
  expect(renders[1][1].crossfade).toBe(8);
});

test("picking another candidate moves the window", async ({ page }) => {
  await openEditor(page);
  await page.getByTestId("loop-cand-2").click();
  await expect(page.getByTestId("loop-cand-2")).toHaveAttribute("aria-pressed", "true");
  await page.waitForTimeout(600);
  const renders = await callsOf(page, "RenderLoopPreview");
  expect(renders.at(-1)[1]).toMatchObject({ in: 53, out: 114 });
});

test("Show seam swaps in the seam preview, then back", async ({ page }) => {
  await openEditor(page);
  await page.getByTestId("loop-show-seam").click();
  await expect(page.getByTestId("loop-preview")).toHaveAttribute("src", "/media/pack/seam");
  await expect(page.getByTestId("loop-preview")).toHaveAttribute("src", /\/media\/pack\/pv\d+/, { timeout: 3000 });
});

test("Save sends the current settings and closes", async ({ page }) => {
  await openEditor(page);
  await page.getByTestId("loop-pingpong").check();
  await page.getByTestId("loop-save").click();
  await expect(page.getByTestId("loop-editor")).toHaveCount(0);
  const saves = await callsOf(page, "SaveLoop");
  expect(saves.length).toBe(1);
  expect(saves[0][1]).toMatchObject({ in: 17, out: 74, pingPong: true });
  expect((await callsOf(page, "CloseLoopEditor")).length).toBe(1);
});

test("Escape cancels", async ({ page }) => {
  await openEditor(page);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("loop-editor")).toHaveCount(0);
  expect((await callsOf(page, "CloseLoopEditor")).length).toBe(1);
  expect((await callsOf(page, "SaveLoop")).length).toBe(0);
});

test("while saving, controls and Escape are locked", async ({ page }) => {
  await openEditor(page);
  await page.evaluate(() => {
    window.go.main.App.SaveLoop = (...a) => { window.__calls.push(["SaveLoop", ...a]); return new Promise(() => {}); };
  });
  await page.getByTestId("loop-save").click();
  await expect(page.getByTestId("loop-crossfade")).toBeDisabled();
  await expect(page.getByTestId("loop-show-seam")).toBeDisabled();
  await expect(page.getByTestId("loop-cancel")).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("loop-editor")).toBeVisible();
  expect((await callsOf(page, "CloseLoopEditor")).length).toBe(0);
});

test("a superseded render is not shown as an error", async ({ page }) => {
  await openEditor(page);
  await page.evaluate(() => {
    window.go.main.App.RenderSeamPreview = () => Promise.reject("superseded by a newer render");
  });
  await page.getByTestId("loop-show-seam").click();
  await page.waitForTimeout(200);
  await expect(page.getByTestId("loop-editor")).not.toContainText("superseded");
});
