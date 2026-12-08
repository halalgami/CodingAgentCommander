import { test, expect } from "@playwright/test";

// A routed launch whose pre-launch check fails: Go rejects LaunchSession with
// "preflight:" + JSON (preflight.go). Driven through the history drawer, which
// is the shortest real path to launch() in a plain browser.
const BLOCK = {
  modelID: "ollama-glm-5.3", kind: "billing", status: 402,
  title: "Ollama · glm-5.3 is out of credit or over its plan limit.",
  detail: "litellm.BadRequestError: Payment required",
};

async function stub(page, { block = BLOCK, warning = "" } = {}) {
  await page.addInitScript(({ block, warning }) => {
    window.__launches = [];
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProjects: async () => [{ folder: "/Users/me/alpha", label: "alpha", lastModelID: "ollama-glm-5.3",
        lastOpened: 1, openCount: 1, pinned: false, missing: false }],
      Config: async () => ([
        { id: "ollama-glm-5.3", label: "Ollama · glm-5.3", provider: "ollama-cloud", routed: true, ready: true },
      ]),
      ListProviders: async () => [],
      KeyStatus: async () => ({}),
      LaunchSession: async (folder, modelID, rc, profile, remember, skipCheck) => {
        window.__launches.push({ folder, modelID, skipCheck });
        if (block && !skipCheck) throw "preflight:" + JSON.stringify(block);
        return { windowID: "w1", name: "alpha", model: modelID, warning };
      },
      ListSessions: async () => [],
    });
  }, { block, warning });
}

async function launchAlpha(page) {
  await page.goto("/?nointro");
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-/Users/me/alpha").click();
  await page.getByTestId("launch-confirm-go").click();
}

test("a failed check stops the launch and explains why", async ({ page }) => {
  await stub(page);
  await launchAlpha(page);
  await expect(page.getByTestId("preflight")).toBeVisible();
  await expect(page.getByTestId("preflight-title")).toHaveText(BLOCK.title);
  await expect(page.getByTestId("preflight-detail")).toHaveText(BLOCK.detail);
  // Enter on a failed check must not launch into the failure: Cancel has focus.
  await expect(page.getByTestId("preflight-cancel")).toBeFocused();
  // The raw "preflight:{...}" string never reaches the inline launch error.
  await expect(page.getByTestId("launch-error")).toHaveCount(0);
  expect(await page.evaluate(() => window.__launches)).toEqual([
    { folder: "/Users/me/alpha", modelID: "ollama-glm-5.3", skipCheck: false },
  ]);
});

test("launch anyway repeats the launch with the check skipped", async ({ page }) => {
  await stub(page);
  await launchAlpha(page);
  await page.getByTestId("preflight-anyway").click();
  await expect(page.getByTestId("preflight")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => window.__launches.length)).toBe(2);
  expect((await page.evaluate(() => window.__launches))[1]).toEqual(
    { folder: "/Users/me/alpha", modelID: "ollama-glm-5.3", skipCheck: true });
});

test("open providers closes the modal and opens the providers drawer", async ({ page }) => {
  await stub(page);
  await launchAlpha(page);
  await page.getByTestId("preflight-providers").click();
  await expect(page.getByTestId("preflight")).toHaveCount(0);
  await expect(page.getByTestId("drawer-providers")).toBeVisible();
});

test("an unreachable endpoint does not offer Providers", async ({ page }) => {
  await stub(page, { block: { ...BLOCK, kind: "unreachable", title: "Can't reach the provider." } });
  await launchAlpha(page);
  await expect(page.getByTestId("preflight")).toBeVisible();
  await expect(page.getByTestId("preflight-providers")).toHaveCount(0);
});

test("escape cancels without launching again", async ({ page }) => {
  await stub(page);
  await launchAlpha(page);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("preflight")).toHaveCount(0);
  expect(await page.evaluate(() => window.__launches.length)).toBe(1);
});

test("an unsure check launches and shows its warning", async ({ page }) => {
  await stub(page, { block: null, warning: "Launched Ollama · glm-5.3, but couldn't confirm it works: rate limited" });
  await launchAlpha(page);
  await expect(page.getByTestId("preflight")).toHaveCount(0);
  await expect(page.getByTestId("toasts")).toContainText("couldn't confirm it works");
});
