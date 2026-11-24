import { test, expect } from "@playwright/test";

// Settings is split into five tabs, one group visible at a time (owner, 2026-11-22).

async function openSettings(page) {
  await page.goto("/?nointro");
  await page.getByTestId("open-settings").click();
  await expect(page.getByTestId("drawer-settings")).toBeVisible();
}

const tab = (page, id) => page.getByTestId("settings-tab-" + id);

test("five tabs, Look first and selected", async ({ page }) => {
  await openSettings(page);
  const tabs = page.getByRole("tab");
  await expect(tabs).toHaveText(["Look", "Terminal", "Sessions", "Companion", "Raid"]);
  await expect(tab(page, "look")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("accent-hue")).toBeVisible();
  await expect(page.getByTestId("ambient-motion-toggle")).toBeVisible();
  await expect(page.getByTestId("scanlines-toggle")).toBeVisible();
  await expect(page.getByTestId("font-size")).toHaveCount(0);
});

test("each tab shows only its own group", async ({ page }) => {
  await openSettings(page);
  await tab(page, "terminal").click();
  await expect(page.getByTestId("font-size")).toBeVisible();
  await expect(page.getByTestId("accent-hue")).toHaveCount(0);
  await tab(page, "sessions").click();
  await expect(page.getByTestId("rc-auto-toggle")).toBeVisible();
  await expect(page.getByTestId("settings-machines")).toBeVisible();
  await tab(page, "companion").click();
  await expect(page.getByTestId("companion-kind-select")).toBeVisible();
  await expect(page.getByTestId("ambient-motion-toggle")).toHaveCount(0);
  await tab(page, "raid").click();
  await expect(page.getByRole("tabpanel")).toContainText("Built-in heroines");
  await expect(page.getByTestId("replay-intro")).toBeVisible(); // footer on every tab
});

test("arrow keys move between tabs", async ({ page }) => {
  await openSettings(page);
  await tab(page, "look").focus();
  await page.keyboard.press("ArrowRight");
  await expect(tab(page, "terminal")).toHaveAttribute("aria-selected", "true");
  await expect(tab(page, "terminal")).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await expect(tab(page, "raid")).toHaveAttribute("aria-selected", "true"); // wraps
  await page.keyboard.press("Home");
  await expect(tab(page, "look")).toHaveAttribute("aria-selected", "true");
});

test("reopening Settings returns to the last tab", async ({ page }) => {
  await openSettings(page);
  await tab(page, "companion").click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("drawer-settings")).toHaveCount(0);
  await page.getByTestId("open-settings").click();
  await expect(tab(page, "companion")).toHaveAttribute("aria-selected", "true");
});

test("other parts of the app can open a given tab", async ({ page }) => {
  await page.goto("/?nointro");
  await page.evaluate(() => window.__openSettings("sessions"));
  await expect(tab(page, "sessions")).toHaveAttribute("aria-selected", "true");
});

test("the companion kind is a dropdown", async ({ page }) => {
  await openSettings(page);
  await tab(page, "companion").click();
  const sel = page.getByTestId("companion-kind-select");
  await expect(sel).toContainText("Off");
  await sel.getByRole("button").first().click();
  await expect(sel.getByRole("option")).toContainText(["Sidebar companion", "Off"]);
});

test("the kind menu shows every option in full, inside the drawer", async ({ page }) => {
  await openSettings(page);
  await tab(page, "companion").click();
  const sel = page.getByTestId("companion-kind-select");
  await sel.getByRole("button").first().click();
  const list = sel.getByRole("listbox");
  // No horizontal scrollbar: nothing is clipped.
  expect(await list.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  for (const o of await sel.getByRole("option").all()) {
    expect(await o.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  }
  const drawer = await page.getByTestId("drawer-settings").boundingBox();
  const box = await list.boundingBox();
  expect(box.x).toBeGreaterThanOrEqual(drawer.x);
  expect(box.x + box.width).toBeLessThanOrEqual(drawer.x + drawer.width);
});

test("the pack-folder help is behind a ? button", async ({ page }) => {
  await openSettings(page);
  await tab(page, "companion").click();
  await page.evaluate(() => { window.__app.companionCfg.kind = "panel"; });
  await expect(page.getByTestId("companion-pack-help")).toHaveCount(0);
  await page.getByTestId("companion-pack-help-toggle").click();
  await expect(page.getByTestId("companion-pack-help")).toContainText("manifest.json");
});
