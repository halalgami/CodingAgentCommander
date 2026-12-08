import { test, expect } from "@playwright/test";

// Phase C: the Capabilities drawer (profile cards, built-ins, Helpers status)
// and the profile editor (spec §6.5).

const base = { imageText: "mac", pdf: "mac", helperOnlyLowText: true, reasoning: "off", awsGuard: true, overrides: [] };
const BUILTINS = [
  { profile: { ...base, id: "ollama-first", name: "Ollama Cloud first", imageHelper: { provider: "ollama-cloud", model: "" }, search: "ollama" }, builtIn: true, default: true, folders: ["/Users/me/a"] },
  { profile: { ...base, id: "aws-only", name: "AWS only", imageHelper: { provider: "bedrock", model: "" }, search: "agentcore" }, builtIn: true, default: false, folders: [] },
  { profile: { ...base, id: "private", name: "Private (this Mac)", imageHelper: { provider: "local", model: "" }, search: "off" }, builtIn: true, default: false, folders: [] },
];
const HELPERS = [
  { name: "macOS OCR & PDF", state: "ready", detail: "Built into macOS; runs on this Mac." },
  { name: "Ollama Cloud vision", state: "ready", detail: "Uses Ollama · kimi-k3." },
  { name: "Bedrock vision", state: "needs-setup", detail: "Needs AWS keys and Qwen3-VL in Models (Bedrock → Discover)." },
  { name: "Ollama search", state: "ready", detail: "Uses the Ollama key; queries go to ollama.com." },
  { name: "AgentCore search", state: "needs-setup", detail: "Needs AWS keys and the bedrock-agentcore:InvokeWebSearch permission." },
  { name: "Local models", state: "needs-setup", detail: "Coming with local models (phase D)." },
];

async function stub(page) {
  await page.addInitScript(({ builtins, helpers }) => {
    const state = { user: [], def: "ollama-first", calls: [] };
    window.__state = state;
    const views = () => builtins.map((v) => ({ ...v, default: v.profile.id === state.def }))
      .concat(state.user.map((p) => ({ profile: p, builtIn: false, default: p.id === state.def, folders: [] })));
    window.go = { main: { App: {
      Config: async () => [{ id: "glm", label: "Ollama · glm-5.3", provider: "ollama-cloud", routed: true, ready: true }],
      Models: async () => [
        { id: "glm", label: "Ollama · glm-5.3", provider: "ollama-cloud", routed: true, capabilities: ["tools"] },
        { id: "ollama-kimi-k3", label: "Ollama · kimi-k3", provider: "ollama-cloud", routed: true, capabilities: ["tools", "vision"] },
      ],
      ListProviders: async () => [], KeyStatus: async () => [], ListSessions: async () => [], ListProjects: async () => [],
      ListProfiles: async () => views(),
      HelperStatus: async () => helpers,
      SaveProfile: async (p) => {
        state.calls.push(["SaveProfile", JSON.parse(JSON.stringify(p))]);
        const id = p.id || p.name.toLowerCase().replace(/[^a-z0-9]+/g, "-");
        state.user = state.user.filter((q) => q.id !== id).concat([{ ...p, id }]);
      },
      DeleteProfile: async (id) => { state.calls.push(["DeleteProfile", id]); state.user = state.user.filter((q) => q.id !== id); },
      SetDefaultProfile: async (id) => { state.calls.push(["SetDefaultProfile", id]); state.def = id; },
      ProfileSummary: async () => ({ lines: [], mismatch: "", native: false }),
      LaunchProfile: async () => "ollama-first",
    } } };
  }, { builtins: BUILTINS, helpers: HELPERS });
  await page.goto("/?nointro");
  await page.getByTestId("open-capabilities").click();
  await expect(page.getByTestId("drawer-capabilities")).toBeVisible();
}

const calls = (page) => page.evaluate(() => window.__state.calls);

test("drawer lists built-ins and helpers", async ({ page }) => {
  await stub(page);
  for (const id of ["ollama-first", "aws-only", "private"]) {
    await expect(page.getByTestId("profile-card-" + id)).toBeVisible();
  }
  const ollama = page.getByTestId("profile-card-ollama-first");
  await expect(ollama).toContainText("Built-in");
  await expect(ollama).toContainText("1 folder · default");
  await expect(ollama).toContainText("Web search: Ollama (ollama.com)");
  await expect(page.getByTestId("profile-card-aws-only")).toContainText("AWS");
  await expect(page.getByTestId("helpers-status").getByRole("listitem")).toHaveCount(6);
  await expect(page.getByTestId("helpers-status")).toContainText("bedrock-agentcore:InvokeWebSearch");
});

test("duplicate opens editor with copy", async ({ page }) => {
  await stub(page);
  await page.getByTestId("profile-duplicate-aws-only").click();
  await expect(page.getByTestId("drawer-profile-editor")).toBeVisible();
  await expect(page.getByTestId("pe-name")).toHaveValue("AWS only copy");
  await expect(page.getByTestId("pe-search")).toHaveValue("agentcore");
  await page.getByTestId("pe-save").click();
  await expect(page.getByTestId("drawer-capabilities")).toBeVisible();
  const c = await calls(page);
  expect(c[0][0]).toBe("SaveProfile");
  expect(c[0][1]).toMatchObject({ id: "", name: "AWS only copy", search: "agentcore", imageHelper: { provider: "bedrock" }, awsGuard: true });
  await expect(page.getByTestId("profile-card-aws-only-copy")).toBeVisible();
});

test("guard off needs acknowledgement", async ({ page }) => {
  await stub(page);
  await page.getByTestId("new-profile").click();
  await page.getByTestId("pe-name").fill("Loose");
  await expect(page.getByTestId("guard-off-warning")).toHaveCount(0);
  await page.getByTestId("pe-guard").uncheck();
  await expect(page.getByTestId("guard-off-warning")).toContainText("Bedrock sessions may then send images and searches outside AWS.");
  await expect(page.getByTestId("pe-save")).toBeDisabled();
  await page.getByTestId("pe-guard-ack").check();
  await expect(page.getByTestId("pe-save")).toBeEnabled();
});

test("save calls SaveProfile and card updates", async ({ page }) => {
  await stub(page);
  await page.getByTestId("new-profile").click();
  await page.getByTestId("pe-name").fill("Team work");
  await page.getByTestId("pe-helper-provider").selectOption("ollama-cloud");
  await page.getByTestId("pe-helper-model").selectOption("ollama-kimi-k3");
  await page.getByTestId("pe-search").selectOption("ollama");
  await page.getByTestId("pe-reasoning").selectOption("follow");
  await expect(page.getByTestId("pe-summary")).toContainText("described by Ollama · kimi-k3");
  await page.getByTestId("pe-save").click();
  const card = page.getByTestId("profile-card-team-work");
  await expect(card).toBeVisible();
  await expect(card).toContainText("Reasoning: follows Claude Code's effort");
  expect((await calls(page))[0][1]).toMatchObject({ name: "Team work", imageHelper: { provider: "ollama-cloud", model: "ollama-kimi-k3" }, search: "ollama", reasoning: "follow" });
});

test("duplicate name is refused before saving", async ({ page }) => {
  await stub(page);
  await page.getByTestId("new-profile").click();
  await page.getByTestId("pe-name").fill("aws only");
  await expect(page.getByTestId("pe-error")).toContainText('A profile named "AWS only" already exists.');
  await expect(page.getByTestId("pe-save")).toBeDisabled();
});

test("delete refuses built-in", async ({ page }) => {
  await stub(page);
  await page.getByTestId("profile-view-aws-only").click();
  await expect(page.getByTestId("drawer-profile-editor")).toBeVisible();
  await expect(page.getByTestId("pe-delete")).toHaveCount(0);
  await expect(page.getByTestId("pe-save")).toHaveCount(0);
  await expect(page.getByTestId("pe-name")).toBeDisabled();
  await expect(page.getByTestId("pe-duplicate")).toBeVisible();
});

test("delete removes a user profile", async ({ page }) => {
  await stub(page);
  await page.getByTestId("new-profile").click();
  await page.getByTestId("pe-name").fill("Temp");
  await page.getByTestId("pe-save").click();
  await page.getByTestId("profile-edit-temp").click();
  await page.getByTestId("pe-delete").click();
  await page.getByTestId("pe-delete-yes").click();
  await expect(page.getByTestId("profile-card-temp")).toHaveCount(0);
  expect((await calls(page)).map((c) => c[0])).toEqual(["SaveProfile", "DeleteProfile"]);
});

test("set default moves the marker", async ({ page }) => {
  await stub(page);
  await page.getByTestId("profile-default-private").click();
  await expect(page.getByTestId("profile-usage-private")).toContainText("default");
  await expect(page.getByTestId("profile-usage-ollama-first")).not.toContainText("default");
  expect(await calls(page)).toEqual([["SetDefaultProfile", "private"]]);
});
