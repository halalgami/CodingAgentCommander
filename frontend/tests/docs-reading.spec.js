import { test, expect } from "@playwright/test";
import { stubDocs, FILES, openDirect } from "./docs-helpers.js";

// Reading mode, contents and the helper toggle (docs-library spec, revision
// 2026-12-13; Phase D Task 2).
const NAV = '<nav class="doc-contents" aria-label="Contents"><ol>' +
  '<li class="l1"><a href="#h-1">Alpha</a></li><li class="l2"><a href="#h-2">Beta</a></li>' +
  '<li class="l2"><a href="#h-3">Gamma</a></li></ol></nav>';
const LONG = {
  ...FILES,
  "long.md": {
    html: '<h1 id="h-1">Alpha</h1><p>a</p><h2 id="h-2">Beta</h2><p>b</p><h2 id="h-3">Gamma</h2><p>c</p>',
    headings: [{ level: 1, text: "Alpha", id: "h-1" }, { level: 2, text: "Beta", id: "h-2" }, { level: 2, text: "Gamma", id: "h-3" }],
    contentsHtml: NAV,
    type: "guide",
  },
  "short.md": {
    html: '<h1 id="h-1">One</h1><h2 id="h-2">Two</h2>',
    headings: [{ level: 1, text: "One", id: "h-1" }, { level: 2, text: "Two", id: "h-2" }],
    type: "guide",
  },
};

async function width(page, testid) {
  const b = await page.getByTestId(testid).boundingBox();
  return b ? b.width : 0;
}

test("opening a document collapses the list to a rail and widens the reader", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "long.md");
  await expect(page.getByTestId("docs-rail")).toBeVisible();
  await expect(page.getByTestId("docs-list")).toHaveCount(0);
  expect(Math.round(await width(page, "docs-rail"))).toBe(44);
  const panel = await width(page, "docs-library");
  expect(await width(page, "docs-reader")).toBeGreaterThan(panel * 0.6 - (await width(page, "docs-helper-slot")));
});

test("≡ and ⌘\\ bring the list back and hide it again", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "long.md");
  await page.getByTestId("docs-rail-list").click();
  await expect(page.getByTestId("docs-list")).toBeVisible();
  await page.getByTestId("docs-library").focus();
  await page.keyboard.press("Meta+Backslash");
  await expect(page.getByTestId("docs-list")).toHaveCount(0);
  await page.keyboard.press("Meta+Backslash");
  await expect(page.getByTestId("docs-list")).toBeVisible();
  // Picking a document collapses it again.
  await page.getByTestId("docs-row-short.md").click();
  await expect(page.getByTestId("docs-rail")).toBeVisible();
});

test("contents shows the headings inside the frame and jumps there", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "long.md");
  await page.getByTestId("docs-rail-contents").click();
  const fr = page.frameLocator('[data-testid="docs-frame"]');
  await expect(fr.locator("nav.doc-contents a")).toHaveText(["Alpha", "Beta", "Gamma"]);
  const srcdoc = await page.getByTestId("docs-frame").getAttribute("srcdoc");
  expect(srcdoc).toContain('<base href="about:srcdoc">');
  // Hidden: slid out of view, not re-rendered (re-rendering lost your place).
  await page.getByTestId("docs-rail-contents").click();
  await expect(page.getByTestId("docs-frame-wrap")).toHaveAttribute("data-contents", "hidden");
  const frameBox = await page.getByTestId("docs-frame").boundingBox();
  const wrapBox = await page.getByTestId("docs-frame-wrap").boundingBox();
  expect(Math.round(wrapBox.x - frameBox.x)).toBe(240);
  expect(await page.getByTestId("docs-frame").getAttribute("srcdoc")).toBe(srcdoc);
});

// Showing or hiding contents keeps your place: what you were reading stays on
// screen (it used to reload the document and jump back to the top). The text
// rewraps to the narrower column, so it can move by a few lines.
test("toggling contents keeps the reading position", async ({ page }) => {
  const filler = Array.from({ length: 80 }, (_, i) => `<p>line ${i} ${"word ".repeat(12)}</p>`).join("");
  const DOC = { ...LONG, "long.md": { ...LONG["long.md"], html: '<h1 id="h-1">Alpha</h1>' + filler + '<h2 id="h-2">Beta</h2>' + filler + '<h2 id="h-3">Gamma</h2><p>c</p>' } };
  await stubDocs(page, DOC);
  await openDirect(page, "long.md");
  const fr = page.frameLocator('[data-testid="docs-frame"]');
  await fr.locator("h2#h-2").waitFor();
  const box = await page.getByTestId("docs-frame").boundingBox();
  // Read down to "Beta", well past the top.
  await fr.locator("h2#h-2").scrollIntoViewIfNeeded();
  await expect.poll(async () => (await fr.locator("h1#h-1").boundingBox())?.y ?? 0).toBeLessThan(box.y - 500);
  const onScreen = async () => {
    const y = (await fr.locator("h2#h-2").boundingBox()).y;
    return y > box.y - 5 && y < box.y + box.height - 20;
  };
  expect(await onScreen()).toBe(true);
  await page.getByTestId("docs-rail-contents").click();
  await expect(fr.locator("nav.doc-contents a")).toHaveText(["Alpha", "Beta", "Gamma"]);
  await page.waitForTimeout(150);
  expect(await onScreen()).toBe(true);
  await page.getByTestId("docs-rail-contents").click();
  await page.waitForTimeout(150);
  expect(await onScreen()).toBe(true);
});

test("a document with two headings offers no contents", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "short.md");
  await expect(page.getByTestId("docs-rail")).toBeVisible();
  await expect(page.getByTestId("docs-rail-contents")).toHaveCount(0);
});

test("the helper toggle shows its state, answers ⌘⇧H and is remembered", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "long.md");
  const btn = page.getByTestId("helper-toggle");
  await expect(btn).toHaveAttribute("aria-pressed", "true");
  await expect(btn).toHaveClass(/on/);
  await expect(btn).toContainText("◨");
  await page.getByTestId("docs-library").focus();
  await page.keyboard.press("Meta+Shift+H");
  await expect(page.getByTestId("docs-helper-slot")).toHaveCount(0);
  await expect(btn).toHaveAttribute("aria-pressed", "false");
  await page.getByTestId("docs-close").click();
  await page.evaluate(() => window.__openDoc("/Users/me/proj", "long.md"));
  await expect(page.getByTestId("docs-helper-slot")).toHaveCount(0);
  await page.getByTestId("helper-toggle").click();
  await expect(page.getByTestId("docs-helper-slot")).toBeVisible();
});

test("with nothing selected the list is full and there is no rail", async ({ page }) => {
  await stubDocs(page, LONG);
  await page.goto("/?nointro");
  await page.waitForFunction(() => typeof window.__openDocsList === "function");
  await page.evaluate(() => window.__openDocsList("/Users/me/proj", "", false));
  await expect(page.getByTestId("docs-list")).toBeVisible();
  await expect(page.getByTestId("docs-rail")).toHaveCount(0);
});

test("a click on the reader bar returns focus to the panel so shortcuts work", async ({ page }) => {
  await stubDocs(page, LONG);
  await openDirect(page, "long.md");
  await page.frameLocator('[data-testid="docs-frame"]').locator("h1").click();
  await page.getByTestId("docs-reader-bar").click({ position: { x: 5, y: 5 } });
  await page.keyboard.press("Meta+Backslash");
  await expect(page.getByTestId("docs-list")).toBeVisible();
});
