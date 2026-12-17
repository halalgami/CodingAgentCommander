import { test, expect } from "@playwright/test";

// Phase D Task 11: the first time a local model needs the user's own Ollama,
// Commander asks; "Don't ask again" is remembered and can be undone in
// Settings. Start re-runs exactly what was asked for.
async function boot(page) {
  await page.addInitScript(() => {
    window.__calls = [];
    window.__running = false;
    window.__setting = false;
    const rec = (name, args) => window.__calls.push([name, ...args]);
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      Config: async () => [{ id: "local-talk:8b", label: "talk:8b", routed: true, ready: true, default: true, provider: "ollama-local", launchable: true }],
      ListSessions: async () => (window.__launched ? [{ windowID: "@9", name: "proj", model: "local-talk:8b" }] : []),
      ListProjects: async () => [],
      LaunchProfile: async () => "",
      LaunchSession: async (...args) => {
        rec("LaunchSession", args);
        if (!window.__running) throw "local-needs-start:app";
        window.__launched = true;
        return { windowID: "@9" };
      },
      StartLocalOllama: async (...args) => { rec("StartLocalOllama", args); window.__running = true; if (args[0]) window.__setting = true; },
      LocalSettings: async () => ({ startWithoutAsking: window.__setting }),
      SetLocalSettings: async (v) => { rec("SetLocalSettings", [v]); window.__setting = !!v.startWithoutAsking; },
    });
  });
  await page.goto("/?nointro");
  await page.evaluate(() => { window.__app && (window.__app.folder = "/Users/me/proj"); });
}

test("launch asks, then Start with Don't ask again re-runs the same launch", async ({ page }) => {
  await boot(page);
  await page.getByTestId("folder-input").fill("/Users/me/proj");
  await page.getByTestId("launch-button").click();
  const modal = page.getByTestId("local-start");
  await expect(modal).toBeVisible();
  await expect(modal).toContainText("Ollama isn't running");
  await modal.getByTestId("local-start-remember").check();
  await modal.getByTestId("local-start-go").click();
  await expect(modal).toHaveCount(0);
  const calls = await page.evaluate(() => window.__calls);
  expect(calls.map((c) => c[0])).toEqual(["LaunchSession", "StartLocalOllama", "LaunchSession"]);
  expect(calls[1][1]).toBe(true);
  expect(calls[2].slice(1)).toEqual(calls[0].slice(1)); // exactly the same launch
});

test("Cancel launches nothing", async ({ page }) => {
  await boot(page);
  await page.getByTestId("folder-input").fill("/Users/me/proj");
  await page.getByTestId("launch-button").click();
  await page.getByTestId("local-start-cancel").click();
  await expect(page.getByTestId("local-start")).toHaveCount(0);
  const names = await page.evaluate(() => window.__calls.map((c) => c[0]));
  expect(names).toEqual(["LaunchSession"]);
});

test("Settings shows and changes the setting", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__setting = true; });
  await page.getByTestId("open-settings").click();
  await page.getByTestId("settings-tab-sessions").click();
  const box = page.getByTestId("local-start-toggle");
  await expect(box).toBeChecked();
  await box.uncheck();
  const last = await page.evaluate(() => window.__calls.at(-1));
  expect(last).toEqual(["SetLocalSettings", { startWithoutAsking: false }]);
});

test("the pending card says when a local model is loading into memory", async ({ page }) => {
  await page.addInitScript(() => {
    window.__handlers = {};
    window.runtime = Object.assign(window.runtime || {}, {
      EventsOnMultiple: (name, cb) => { (window.__handlers[name] ||= []).push(cb); return () => {}; },
      EventsOff: () => {}, EventsEmit: () => {},
    });
    window.go = { main: { App: {
      Config: async () => [{ id: "local-talk:8b", label: "talk:8b", routed: true, ready: true, default: true, provider: "ollama-local", launchable: true }],
      ListSessions: async () => [], ListProjects: async () => [], LaunchProfile: async () => "",
      LaunchSession: () => new Promise(() => {}),
    } } };
  });
  await page.goto("/?nointro");
  await page.getByTestId("folder-input").fill("/Users/me/proj");
  await page.getByTestId("launch-button").click();
  await page.evaluate(() => (window.__handlers["local:loading"] || []).forEach((cb) => cb("talk:8b")));
  await expect(page.getByTestId("pending-local-loading")).toHaveText("Loading talk:8b into memory…");
});
