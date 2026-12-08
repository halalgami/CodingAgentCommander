import { test, expect } from "@playwright/test";

// Phase B review fixes: Discover must refresh the catalog so retired flags show,
// "Remove all retired" must confirm in-app (Wails on macOS cancels window.confirm
// silently), and removing a retired model from the launch warning must leave a
// launchable selection.
async function stub(page) {
  await page.addInitScript(() => {
    const state = {
      catalog: [
        { id: "ollama-minimax-m2.7", label: "Ollama · minimax-m2.7", provider: "ollama-cloud", upstream: "ollama_chat/minimax-m2.7", routed: true, retired: false },
        { id: "ollama-glm-5.3", label: "Ollama · glm-5.3", provider: "ollama-cloud", upstream: "ollama_chat/glm-5.3", routed: true, retired: false },
      ],
      launched: [],
    };
    window.__state = state;
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProviders: async () => [{ type: "ollama-cloud", defined: true, active: true, apiBase: "https://ollama.com", region: "", modelCnt: state.catalog.length }],
      KeyStatus: async () => [{ env: "OLLAMA_API_KEY", set: true, optional: false }],
      // The backend's merge marks minimax retired when Discover runs.
      DiscoverOllamaModels: async () => {
        state.catalog = state.catalog.map((m) => (m.id === "ollama-minimax-m2.7" ? { ...m, retired: true } : m));
        return [{ id: "ollama-glm-5.3", label: "Ollama · glm-5.3", upstream: "ollama_chat/glm-5.3", capabilities: ["completion", "tools"], contextLength: 1048576 }];
      },
      RemoveModel: async (id) => { state.catalog = state.catalog.filter((m) => m.id !== id); },
      Models: async () => state.catalog.slice(),
      Config: async () => state.catalog.map((m) => ({ id: m.id, label: m.label, provider: m.provider, routed: true, ready: true })),
      LaunchSession: async (folder, model) => { state.launched.push(model); return { windowID: "w1" }; },
      ListSessions: async () => [],
      ListProjects: async () => [],
    });
  });
}

test("Discover refreshes the catalog: retired label and Remove all appear", async ({ page }) => {
  await stub(page);
  await page.goto("/?nointro");
  await page.getByTestId("open-models").click();
  await expect(page.getByTestId("model-retired-ollama-minimax-m2.7")).toHaveCount(0);
  await page.getByTestId("discover-ollama-cloud").click();
  await expect(page.getByTestId("model-retired-ollama-minimax-m2.7")).toBeVisible();
  await expect(page.getByTestId("remove-all-retired")).toContainText("Remove all retired (1)");
});

test("Remove all retired confirms in-app, listing the names, then removes", async ({ page }) => {
  await stub(page);
  await page.goto("/?nointro");
  await page.getByTestId("open-models").click();
  await page.getByTestId("discover-ollama-cloud").click();
  await page.getByTestId("remove-all-retired").click();
  const confirmBox = page.getByTestId("remove-retired-confirm");
  await expect(confirmBox).toBeVisible();
  await expect(confirmBox).toContainText("minimax-m2.7");
  await page.getByTestId("remove-retired-yes").click();
  await expect(page.getByTestId("model-retired-ollama-minimax-m2.7")).toHaveCount(0);
  expect(await page.evaluate(() => window.__state.catalog.map((m) => m.id))).toEqual(["ollama-glm-5.3"]);
});

test("Remove from Models in the launch warning leaves a launchable model", async ({ page }) => {
  await stub(page);
  await page.goto("/?nointro");
  await page.getByTestId("open-models").click();
  await page.getByTestId("discover-ollama-cloud").click();
  await expect(page.getByTestId("model-retired-ollama-minimax-m2.7")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByTestId("folder-input").fill("/tmp/project");
  await page.getByTestId("launch-button").click();
  await expect(page.getByTestId("retired-warn")).toBeVisible();
  await page.getByTestId("retired-remove").click();
  await expect(page.getByTestId("retired-warn")).toHaveCount(0);
  await page.getByTestId("launch-button").click();
  await expect.poll(() => page.evaluate(() => window.__state.launched)).toEqual(["ollama-glm-5.3"]);
});
