import { test, expect } from "@playwright/test";

// After a restart the tmux windows are gone but Claude Code's transcripts are
// not (owner, 2026-11-23): the launch box offers "Resume last chat" next to a
// fresh start, and a readable chat log to check first.

const ROWS_EXTRA = [
  { folder: "/Users/me/live", label: "live", lastModelID: "claude-opus-4-8", lastOpened: 1, openCount: 1, pinned: false, missing: false },
  { folder: "/Users/me/gone", label: "gone", lastModelID: "claude-opus-4-8", lastOpened: 0, openCount: 1, pinned: false, missing: true },
];
const ROWS = [
  { folder: "/Users/me/alpha", label: "alpha", lastModelID: "claude-opus-4-8", lastOpened: 3, openCount: 5, pinned: false, missing: false },
  { folder: "/Users/me/empty", label: "empty", lastModelID: "claude-opus-4-8", lastOpened: 2, openCount: 1, pinned: false, missing: false },
].concat(ROWS_EXTRA);

const LAST = {
  "/Users/me/live": { id: "sid-live", title: "Still going", firstPrompt: "x", updated: new Date().toISOString(), messages: 3, running: true },
  "/Users/me/gone": { id: "sid-gone", title: "Old work", firstPrompt: "x", updated: new Date().toISOString(), messages: 3 },
  "/Users/me/alpha": {
    id: "sid-42", title: "Fix the login bug", firstPrompt: "the login page is broken",
    updated: new Date(Date.now() - 2 * 3600e3).toISOString(), messages: 12,
  },
};

const LOG = [
  { role: "user", text: "مرحبا، أصلح الخطأ", time: "2026-11-20T15:40:08Z" },
  { role: "assistant", text: "Fixed it.", time: "2026-11-20T15:40:13Z" },
];

async function stub(page) {
  await page.addInitScript(({ rows, last, log }) => {
    window.__launches = [];
    window.go = { main: { App: {
      ListProjects: async () => rows.slice(),
      Config: async () => ([
        { id: "claude-opus-4-8", label: "Opus 4.8", routed: false, ready: true },
        { id: "claude-sonnet-5", label: "Sonnet 5", routed: false, ready: true },
      ]),
      LastChat: async (folder) => last[folder] ?? { id: "", title: "", firstPrompt: "", updated: "", messages: 0 },
      ChatLog: async (folder, id) => { window.__logRead = [folder, id]; return log; },
      LaunchSession: async (folder, modelID, rc) => { window.__launches.push({ kind: "new", folder, modelID }); return { windowID: "w1" }; },
      ResumeSession: async (folder, modelID, id, rc) => { window.__launches.push({ kind: "resume", folder, modelID, id }); return { windowID: "w1" }; },
      ListSessions: async () => [],
    } } };
  }, { rows: ROWS, last: LAST, log: LOG });
  await page.goto("/?nointro");
}

async function openBox(page, folder) {
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-" + folder).click();
  await expect(page.getByTestId("launch-confirm")).toBeVisible();
}

test("the box defaults to a fresh start, as before", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await expect(page.getByTestId("launch-mode-new")).toHaveAttribute("aria-checked", "true");
  await page.getByTestId("launch-confirm-go").click();
  expect(await page.evaluate(() => window.__launches)).toEqual([
    { kind: "new", folder: "/Users/me/alpha", modelID: "claude-opus-4-8" },
  ]);
});

test("the box names the last chat and resumes it", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  const resume = page.getByTestId("launch-mode-resume");
  await expect(resume).toContainText("Fix the login bug");
  await expect(resume).toContainText("2h ago");
  await resume.click();
  await expect(page.getByTestId("launch-confirm-go")).toHaveText("Resume");
  await page.getByTestId("launch-confirm-go").click();
  await expect(page.getByTestId("launch-confirm")).toHaveCount(0);
  expect(await page.evaluate(() => window.__launches)).toEqual([
    { kind: "resume", folder: "/Users/me/alpha", modelID: "claude-opus-4-8", id: "sid-42" },
  ]);
});

test("Enter launches the chosen mode", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-mode-resume").click();
  await page.getByTestId("launch-confirm").press("Enter");
  await expect.poll(() => page.evaluate(() => window.__launches.map((l) => l.kind))).toEqual(["resume"]);
});

test("a folder with no chats cannot resume", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/empty");
  await expect(page.getByTestId("launch-mode-resume")).toBeDisabled();
  await expect(page.getByTestId("launch-mode-resume")).toContainText("No earlier chat");
  await expect(page.getByTestId("launch-view-log")).toHaveCount(0);
});

test("View chat shows the conversation, Arabic right to left", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-view-log").click();
  const log = page.getByTestId("chat-log");
  await expect(log).toBeVisible();
  await expect(log).toContainText("Fix the login bug");
  expect(await page.evaluate(() => window.__logRead)).toEqual(["/Users/me/alpha", "sid-42"]);
  const msgs = page.getByTestId("chat-msg");
  await expect(msgs).toHaveCount(2);
  await expect(msgs.nth(0)).toHaveAttribute("data-role", "user");
  const dir = await msgs.nth(0).locator(".text").evaluate((el) => getComputedStyle(el).direction);
  expect(dir).toBe("rtl");
  const dir2 = await msgs.nth(1).locator(".text").evaluate((el) => getComputedStyle(el).direction);
  expect(dir2).toBe("ltr");
});

test("Resume from the chat log launches it", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-view-log").click();
  await page.getByTestId("chat-log-resume").click();
  await expect(page.getByTestId("chat-log")).toHaveCount(0);
  expect(await page.evaluate(() => window.__launches.map((l) => l.kind + ":" + l.id))).toEqual(["resume:sid-42"]);
});

test("closing the chat log goes back to the box", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-view-log").click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("chat-log")).toHaveCount(0);
  await expect(page.getByTestId("launch-confirm")).toBeVisible();
  expect(await page.evaluate(() => window.__launches)).toEqual([]);
});

test("without the LastChat binding the box still settles", async ({ page }) => {
  await stub(page);
  await page.evaluate(() => { delete window.go.main.App.LastChat; });
  await openBox(page, "/Users/me/alpha");
  await expect(page.getByTestId("launch-mode-resume")).toContainText("No earlier chat");
  await expect(page.getByTestId("launch-mode-resume")).toBeDisabled();
});

// Review 2026-11-23: Enter on a focused mode button chose nothing and launched.
test("Enter on a focused mode button picks it, without launching", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-mode-resume").focus();
  await page.keyboard.press("Enter");
  await expect(page.getByTestId("launch-mode-resume")).toHaveAttribute("aria-checked", "true");
  await expect(page.getByTestId("launch-confirm")).toBeVisible();
  expect(await page.evaluate(() => window.__launches)).toEqual([]);
});

test("Enter on View last chat opens the log, without launching", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-view-log").focus();
  await page.keyboard.press("Enter");
  await expect(page.getByTestId("chat-log")).toBeVisible();
  expect(await page.evaluate(() => window.__launches)).toEqual([]);
});

test("a chat that is still running cannot be resumed a second time", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/live");
  await expect(page.getByTestId("launch-mode-resume")).toBeDisabled();
  await expect(page.getByTestId("launch-mode-resume")).toContainText("running");
});

test("after the chat log closes, Escape closes the launch box", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/alpha");
  await page.getByTestId("launch-view-log").click();
  await page.getByTestId("chat-log-close").click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("launch-confirm")).toHaveCount(0);
  await expect(page.getByTestId("drawer-history")).toBeVisible();
});

test("the chat log cannot resume into a folder that is gone", async ({ page }) => {
  await stub(page);
  await openBox(page, "/Users/me/gone");
  await page.getByTestId("launch-view-log").click();
  await expect(page.getByTestId("chat-log-resume")).toBeDisabled();
});
