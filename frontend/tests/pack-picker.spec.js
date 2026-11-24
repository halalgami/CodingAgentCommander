import { test, expect } from "@playwright/test";

// Settings → Companion: installed packs as a thumbnail grid, picked in place
// (owner, 2026-11-23). Stills and loops are told apart on every card.

const LIB = [
  { name: "Blood Elf Paladin", path: "/p/blood", folder: "blood", scenes: 6, thumb: "t-blood", motion: "",
    loops: 0, active: true, hasBase: true, warnings: 0 },
  { name: "Night Elf", path: "/p/night", folder: "night", scenes: 3, thumb: "t-night", motion: "m-night",
    loops: 1, active: false, hasBase: false, warnings: 0 },
];

const PACK = {
  schema: 1, name: "Blood Elf Paladin", slots: { idle: [{ id: "t-blood", file: "idle.png", weight: 1 }] },
  loops: { blend: "oval", slots: {} }, warnings: [],
};

async function openPicker(page, { lib = LIB, reload = true } = {}) {
  if (reload) await page.goto("/?nointro");
  await page.evaluate(({ lib, pack }) => {
    window.__calls = [];
    let library = structuredClone(lib);
    const rec = (name, fn) => (...args) => { window.__calls.push([name, ...args]); return Promise.resolve(fn(...args)); };
    window.go = { main: { App: {
      ListCompanionPacks: rec("ListCompanionPacks", () => structuredClone(library)),
      SelectCompanionPack: rec("SelectCompanionPack", (path) => {
        library = library.map((p) => ({ ...p, active: p.path === path }));
        return path.split("/").pop();
      }),
      ClearCompanionPack: rec("ClearCompanionPack", () => {
        library = library.map((p) => ({ ...p, active: false }));
        return null;
      }),
      LoadCompanionPack: rec("LoadCompanionPack", () => pack),
      GetCompanionConfig: rec("GetCompanionConfig", () => ({
        ...window.__app.companionCfg, packPath: library.find((p) => p.active)?.path ?? "",
      })),
      ExportCompanionPack: rec("ExportCompanionPack", () => ""),
      LoopToolsStatus: rec("LoopToolsStatus", () => ({ ok: true, missing: [], hint: "" })),
      BrowseCompanionPack: rec("BrowseCompanionPack", () => null),
      NewClipPack: rec("NewClipPack", (name) => {
        if (!name.trim()) throw new Error("give the pack a name");
        library = library.map((p) => ({ ...p, active: false }));
        library.push({ name, path: "/p/new", folder: "new", scenes: 0, thumb: "", motion: "",
          loops: 0, active: true, hasBase: false, warnings: 1 });
        return "new";
      }),
    } } };
    window.__app.companionCfg.kind = "panel";
    window.__app.companionCfg.packPath = "/p/blood";
  }, { lib, pack: PACK });
  await page.getByTestId("open-settings").click();
  await page.getByTestId("settings-tab-companion").click();
  await expect(page.getByTestId("pack-grid")).toBeVisible();
}

const card = (page, folder) => page.getByTestId("pack-card-" + folder);

test("one card per pack, the active one marked", async ({ page }) => {
  await openPicker(page);
  await expect(card(page, "blood")).toContainText("Blood Elf Paladin");
  await expect(card(page, "night")).toContainText("Night Elf");
  await expect(card(page, "blood")).toHaveAttribute("aria-pressed", "true");
  await expect(card(page, "night")).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByTestId("companion-clear-pack")).toHaveAttribute("aria-pressed", "false");
});

test("cards count stills and loops separately", async ({ page }) => {
  await openPicker(page);
  await expect(card(page, "blood").getByTestId("pack-stills")).toHaveText("6 stills");
  await expect(card(page, "blood").getByTestId("pack-loops")).toHaveCount(0);
  await expect(card(page, "night").getByTestId("pack-stills")).toHaveText("3 stills");
  await expect(card(page, "night").getByTestId("pack-loops")).toHaveText("▶ 1");
});

test("a pack with loops animates on its card", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" }); // the config forces reduce
  await openPicker(page);
  await expect(card(page, "night").locator("img")).toHaveAttribute("src", "/media/pack/m-night");
  await expect(card(page, "blood").locator("img")).toHaveAttribute("src", "/media/pack/t-blood");
});

test("reduced motion shows the still on a loop card, keeping the ▶", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await openPicker(page);
  await expect(card(page, "night").locator("img")).toHaveAttribute("src", "/media/pack/t-night");
  await expect(card(page, "night").getByTestId("pack-loops")).toBeVisible();
});

test("ambient motion off shows the still on a loop card", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/?nointro");
  await page.evaluate(() => { window.__prefs.ambientMotion = false; });
  await openPicker(page, { reload: false });
  await expect(card(page, "night").locator("img")).toHaveAttribute("src", "/media/pack/t-night");
});

test("clicking a card switches to that pack", async ({ page }) => {
  await openPicker(page);
  await card(page, "night").click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "SelectCompanionPack")))
    .toEqual([["SelectCompanionPack", "/p/night"]]);
  await expect(card(page, "night")).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => page.evaluate(() => window.__app.companionCfg.packPath)).toBe("/p/night");
});

test("None clears the pack", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("companion-clear-pack").click();
  await expect(page.getByTestId("companion-clear-pack")).toHaveAttribute("aria-pressed", "true");
  await expect(card(page, "blood")).toHaveAttribute("aria-pressed", "false");
  expect(await page.evaluate(() => window.__app.companionPack)).toBeNull();
});

test("New pack opens the generator", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("pack-new").click();
  await expect(page.getByTestId("packgen-panel")).toBeVisible();
  await expect(page.getByTestId("drawer-settings")).toHaveCount(0);
});

test("Edit stills opens the generator on the saved pack", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("pack-edit").click();
  await expect(page.getByTestId("packgen-browse")).toBeVisible();
});

test("Delete asks first, from Settings, with the generator closed", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("pack-delete").click();
  await expect(page.getByTestId("packgen-delete-confirm")).toContainText("Blood Elf Paladin");
  await page.getByTestId("packgen-delete-cancel").click();
  await expect(page.getByTestId("packgen-delete-confirm")).toHaveCount(0);
});

test("the strip tells loops, stills and empty states apart", async ({ page }) => {
  await openPicker(page);
  await page.evaluate(() => {
    window.__app.companionPack = {
      name: "Night Elf",
      slots: {
        idle: [{ id: "lp", file: "loop-idle.png", standIn: true }],
        working: [{ id: "st", file: "working.png" }],
      },
      loops: { blend: "oval", slots: { idle: { motionId: "lm", posterId: "lp", seconds: 4.8, seam: "good", hasSource: true } } },
      warnings: [],
    };
  });
  await expect(page.getByTestId("loops-tile-idle")).toHaveAttribute("data-kind", "loop");
  await expect(page.getByTestId("loops-tile-working")).toHaveAttribute("data-kind", "still");
  await expect(page.getByTestId("loops-tile-done")).toHaveAttribute("data-kind", "none");
  await expect(page.getByTestId("loops-row-idle")).toContainText("4.8 s");
  await page.getByTestId("loops-tile-working").click();
  await expect(page.getByTestId("loops-row-working")).toContainText("shows the still image");
  await expect(page.getByTestId("loops-add-working")).toBeVisible();
});

test("New from clips makes an empty pack and lands on its states", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("pack-new-clips").click();
  await page.getByTestId("pack-clips-name").fill("Vaf NS");
  await page.getByTestId("pack-clips-create").click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "NewClipPack")))
    .toEqual([["NewClipPack", "Vaf NS"]]);
  await expect(card(page, "new")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("pack-clips-name")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => window.__calls.some((c) => c[0] === "LoadCompanionPack"))).toBe(true);
});

test("New from clips: Enter creates, Escape cancels, a blank name is refused", async ({ page }) => {
  await openPicker(page);
  await page.getByTestId("pack-new-clips").click();
  await expect(page.getByTestId("pack-clips-create")).toBeDisabled();
  await page.getByTestId("pack-clips-name").press("Escape");
  await expect(page.getByTestId("pack-clips-name")).toHaveCount(0);
  await expect(page.getByTestId("drawer-settings")).toBeVisible();
  await page.getByTestId("pack-new-clips").click();
  await page.getByTestId("pack-clips-name").fill("Mine");
  await page.getByTestId("pack-clips-name").press("Enter");
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "NewClipPack").length)).toBe(1);
});
