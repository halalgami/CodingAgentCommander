import { test, expect } from "@playwright/test";

// Owner, 2026-12-05: after Resume the session took a while to appear (the
// model proxy starting), nothing showed it was coming, and a second click
// launched a duplicate. A launch in flight shows a pending card and blocks a
// second launch until it settles.
async function stub(page) {
  await page.addInitScript(() => {
    window.__launches = [];
    window.__release = null;
    window.go = { main: { App: {
      Config: async () => [{ id: "opus", label: "Opus 5.5", provider: "anthropic", routed: false, ready: true }],
      ListSessions: async () => [], ListProjects: async () => [
        { folder: "/tmp/res", label: "res", lastModelID: "opus", lastOpened: 3, openCount: 2, pinned: false, missing: false }],
      LastChat: async () => ({ id: "sid-1", title: "Old chat", firstPrompt: "x", updated: new Date().toISOString(), messages: 3 }),
      LaunchSession: (folder) => new Promise((res) => { window.__launches.push(["new", folder]); window.__release = () => res({ windowID: "w1" }); }),
      ResumeSession: (folder) => new Promise((res) => { window.__launches.push(["resume", folder]); window.__release = () => res({ windowID: "w1" }); }),
    } } };
  });
  await page.goto("/?nointro");
}

test("a slow resume shows a pending card and blocks a second launch", async ({ page }) => {
  await stub(page);
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-/tmp/res").click();
  await page.getByTestId("launch-mode-resume").click();
  await page.getByTestId("launch-confirm-go").click();
  const pending = page.getByTestId("launch-pending");
  await expect(pending).toBeVisible();
  await expect(pending).toContainText("res");
  await expect(pending).toContainText("Resuming");
  await expect(page.getByTestId("launch-button")).toBeDisabled();
  await expect(page.getByTestId("launch-button")).toHaveText("LAUNCHING…");
  // A second attempt from history while the first is in flight is refused.
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-/tmp/res").click();
  await page.getByTestId("launch-confirm-go").click();
  expect(await page.evaluate(() => window.__launches.length)).toBe(1);
  // Review #11: the refused choice isn't thrown away — the dialog stays open.
  await expect(page.getByTestId("launch-confirm")).toBeVisible();
  await page.getByTestId("launch-confirm-cancel").click();
  await page.evaluate(() => window.__release());
  await expect(pending).toHaveCount(0);
  await expect(page.getByTestId("launch-button")).toBeEnabled();
});

test("a slow launch from the panel shows the pending card too", async ({ page }) => {
  await stub(page);
  await page.getByTestId("folder-input").fill("/tmp/proj");
  await page.getByTestId("launch-button").click();
  await expect(page.getByTestId("launch-pending")).toContainText("Starting");
  await expect(page.getByTestId("launch-pending")).toContainText("proj");
  // A native (Claude) launch starts no proxy, so the card doesn't say it does.
  await expect(page.getByTestId("launch-pending")).not.toContainText("model proxy");
  await page.evaluate(() => window.__release());
  await expect(page.getByTestId("launch-pending")).toHaveCount(0);
});
