import { test, expect } from "@playwright/test";

// Phase D Task 5: a model on this Mac that hasn't passed the session check is
// never offered to launch, and the keyless local provider reads as active.
async function boot(page) {
  await page.addInitScript(() => {
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProviders: async () => [{ type: "ollama-local", defined: true, active: true, apiBase: "", region: "", modelCnt: 2 }],
      KeyStatus: async () => [],
      Models: async () => [],
      Config: async () => [
        { id: "claude-opus-5-5", label: "Opus 5.5", routed: false, ready: true, default: true, provider: "anthropic", launchable: true },
        { id: "local-talk:8b", label: "talk:8b", routed: true, ready: true, provider: "ollama-local", launchable: true },
        { id: "local-eyes:4b", label: "eyes:4b", routed: true, ready: true, provider: "ollama-local", launchable: false },
      ],
      ListSessions: async () => [],
      ListProjects: async () => [],
    });
  });
}

test("the launch picker hides local models that haven't passed the session check", async ({ page }) => {
  await boot(page);
  await page.goto("/?nointro");
  await page.getByTestId("model-select").locator("button.trigger").click();
  const list = page.getByTestId("model-select").getByRole("listbox");
  await expect(list).toContainText("talk:8b");
  await expect(list).not.toContainText("eyes:4b");
});

test("the local provider reads as active without a key", async ({ page }) => {
  await boot(page);
  await page.goto("/?nointro");
  await page.getByTestId("open-providers").click();
  const sec = page.getByTestId("provider-ollama-local");
  await expect(sec).toContainText("Ollama · this Mac");
  await expect(sec).toContainText("● active");
  await expect(sec.locator("input[type=password]")).toHaveCount(0);
});
