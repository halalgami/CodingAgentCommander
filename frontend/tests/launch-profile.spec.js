import { test, expect } from "@playwright/test";
import { stubDash } from "./dashboard-helpers.js";

// Phase C: the launch panel's Profile row (spec §6.5) — pre-filled per folder,
// disabled for native Claude, a non-blocking mismatch warning, "Remember for
// this folder", resume pre-fill, the session card chip, and notices.

const PROFILES = [
  { profile: { id: "ollama-first", name: "Ollama Cloud first" }, builtIn: true, default: true, folders: [] },
  { profile: { id: "aws-only", name: "AWS only" }, builtIn: true, default: false, folders: [] },
  { profile: { id: "private", name: "Private (this Mac)" }, builtIn: true, default: false, folders: [] },
];

async function stub(page, { models, bound = {}, last = {} } = {}) {
  await page.addInitScript(({ models, bound, last, profiles }) => {
    window.__launches = [];
    window.__handlers = {};
    window.runtime = Object.assign(window.runtime || {}, {
      EventsOnMultiple: (name, cb) => { (window.__handlers[name] ||= []).push(cb); return () => {}; },
      EventsOff: () => {}, EventsEmit: () => {},
    });
    window.go = { main: { App: {
      Config: async () => models.map((m) => ({ ...m, ready: true })),
      Models: async () => models.map((m) => ({ ...m })),
      ListProviders: async () => [], KeyStatus: async () => [],
      ListSessions: async () => [], ListProjects: async () => [
        { folder: "/tmp/res", label: "res", lastModelID: models[0].id, lastOpened: 3, openCount: 2, pinned: false, missing: false }],
      ListProfiles: async () => profiles,
      LaunchProfile: async (folder, resume) => (resume ? last[folder] : null) || bound[folder] || "ollama-first",
      ProfileSummary: async (pid, mid) => {
        const m = models.find((x) => x.id === mid);
        if (m && !m.routed) return { lines: [], mismatch: "", native: true };
        if (m?.provider === "ollama-local") return { lines: [`${pid} local`], mismatch: "", native: false,
          memoryWarning: "talk:30b and eyes:12b together need 41.4 GB; this Mac allows about 30.2 GB for models. Expect slowdowns or failed requests.",
          localQueueNote: "Runs one request at a time on this Mac: subagents and the image helper wait their turn." };
        return { lines: [`${pid} does things for ${mid}`, "second line"],
          mismatch: pid === "aws-only" && m?.provider !== "bedrock" ? `This profile keeps work in AWS, but ${m?.label} runs on Ollama Cloud.` : "", native: false };
      },
      ChatLog: async () => [{ role: "user", text: "hi", time: "2026-12-01T10:00:00Z" }],
      LastChat: async (folder) => (folder === "/tmp/res" ? { id: "sid-1", title: "Old chat", firstPrompt: "x", updated: new Date().toISOString(), messages: 3 } : { id: "" }),
      LaunchSession: async (folder, modelID, rc, profile, remember) => { window.__launches.push({ kind: "new", folder, modelID, profile, remember }); return { windowID: "w1" }; },
      ResumeSession: async (folder, modelID, id, rc, profile, remember) => { window.__launches.push({ kind: "resume", folder, modelID, id, profile, remember }); return { windowID: "w1" }; },
    } } };
  }, { models, bound, last, profiles: PROFILES });
  await page.goto("/?nointro");
}

const GLM = { id: "glm", label: "Ollama · glm-5.3", provider: "ollama-cloud", routed: true };
const ERGO = { id: "ergo", label: "Bedrock · Ergo", provider: "bedrock", routed: true };
const OPUS = { id: "opus", label: "Opus 5.5", provider: "anthropic", routed: false };

test("profile row pre-fills from folder binding", async ({ page }) => {
  await stub(page, { models: [ERGO, GLM], bound: { "/tmp/bound": "aws-only" } });
  await page.getByTestId("folder-input").fill("/tmp/bound");
  await expect(page.getByTestId("profile-select")).toContainText("AWS only");
  await expect(page.getByTestId("profile-summary")).toContainText("aws-only does things for ergo");
  await page.getByTestId("launch-button").click();
  await expect.poll(() => page.evaluate(() => window.__launches)).toEqual([
    { kind: "new", folder: "/tmp/bound", modelID: "ergo", profile: "aws-only", remember: false }]);
});

test("native model disables profile row", async ({ page }) => {
  await stub(page, { models: [OPUS, GLM] });
  await page.getByTestId("folder-input").fill("/tmp/x");
  await expect(page.getByTestId("profile-not-needed")).toContainText("Not needed for Claude models");
  await expect(page.getByTestId("profile-select")).toHaveCount(0);
});

test("mismatch warns but launch still works", async ({ page }) => {
  await stub(page, { models: [GLM, ERGO], bound: { "/tmp/m": "aws-only" } });
  await page.getByTestId("folder-input").fill("/tmp/m");
  await expect(page.getByTestId("profile-mismatch")).toContainText("keeps work in AWS");
  await expect(page.getByTestId("launch-anyway")).toBeVisible();
  await expect(page.getByTestId("launch-button")).toBeEnabled();
  await page.getByTestId("pick-aws-model").click();
  await expect(page.getByTestId("model-select")).toContainText("Bedrock · Ergo");
  await expect(page.getByTestId("profile-mismatch")).toHaveCount(0);
});

test("launch anyway launches with the mismatched model", async ({ page }) => {
  await stub(page, { models: [GLM, ERGO], bound: { "/tmp/m": "aws-only" } });
  await page.getByTestId("folder-input").fill("/tmp/m");
  await page.getByTestId("launch-anyway").click();
  await expect.poll(() => page.evaluate(() => window.__launches.map((l) => l.modelID + ":" + l.profile))).toEqual(["glm:aws-only"]);
});

test("remember passes remember=true", async ({ page }) => {
  await stub(page, { models: [GLM] });
  await page.getByTestId("folder-input").fill("/tmp/r");
  await expect(page.getByTestId("profile-select")).toContainText("Ollama Cloud first");
  await page.getByTestId("profile-select").click();
  await page.getByRole("option", { name: "Private (this Mac)" }).click();
  await page.getByTestId("profile-remember").check();
  await page.getByTestId("launch-button").click();
  await expect.poll(() => page.evaluate(() => window.__launches)).toEqual([
    { kind: "new", folder: "/tmp/r", modelID: "glm", profile: "private", remember: true }]);
});

test("resume pre-fills last profile", async ({ page }) => {
  await stub(page, { models: [GLM], bound: { "/tmp/res": "aws-only" }, last: { "/tmp/res": "private" } });
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-/tmp/res").click();
  await expect(page.getByTestId("launch-confirm-profile-select")).toContainText("AWS only");
  await page.getByTestId("launch-mode-resume").click();
  await expect(page.getByTestId("launch-confirm-profile-select")).toContainText("Private (this Mac)");
  await page.getByTestId("launch-confirm-go").click();
  await expect.poll(() => page.evaluate(() => window.__launches)).toEqual([
    { kind: "resume", folder: "/tmp/res", modelID: "glm", id: "sid-1", profile: "private", remember: false }]);
});

test("session card chip shows summary", async ({ page }) => {
  await stubDash(page, {
    windows: [{ windowID: "@1", name: "proj", model: "glm", profile: "aws-only" }],
    stats: { "@1": { sessionID: "s1", title: "t", model: "glm", provider: "ollama-cloud", status: "active", cwd: "/Users/me/proj", contextTokens: 1, contextWindow: 200000, turns: 1 } },
  });
  await page.addInitScript((profiles) => {
    Object.assign(window.go.main.App, {
      ListProfiles: async () => profiles,
      ProfileSummary: async (pid, mid) => ({ lines: [`${pid} for ${mid}`, "Leaves this Mac: images to AWS."], mismatch: "", native: false }),
    });
  }, PROFILES);
  await page.goto("/?nointro");
  const chip = page.getByTestId("session-profile-chip");
  await expect(chip).toContainText("AWS only");
  await chip.click();
  await expect(page.getByTestId("session-profile-summary")).toContainText("aws-only for glm");
  await expect(page.getByTestId("session-profile-summary")).toContainText("Leaves this Mac: images to AWS.");
});

test("capability notice toasts once", async ({ page }) => {
  await stub(page, { models: [GLM] });
  await expect.poll(() => page.evaluate(() => (window.__handlers["capability:notice"] || []).length)).toBeGreaterThan(0);
  await page.evaluate(() => {
    const n = { tag: "t1", session: "proj", message: "Ollama · kimi-k3 couldn't describe an image; using text read on this Mac." };
    for (const cb of window.__handlers["capability:notice"]) { cb(n); cb(n); }
  });
  await expect(page.getByTestId("toast")).toHaveCount(1);
  await expect(page.getByTestId("toast")).toContainText("proj: Ollama · kimi-k3 couldn't describe an image");
});

// Review #12: "Remember for this folder" is a per-launch choice; left ticked it
// would silently bind the next folder too.
test("remember is cleared after a launch", async ({ page }) => {
  await stub(page, { models: [GLM] });
  await page.getByTestId("folder-input").fill("/tmp/r");
  await page.getByTestId("profile-remember").check();
  await page.getByTestId("launch-button").click();
  await expect.poll(() => page.evaluate(() => window.__launches.length)).toBe(1);
  await expect(page.getByTestId("profile-remember")).not.toBeChecked();
});

test("chat-log resume leaves the panel's profile alone", async ({ page }) => {
  await stub(page, { models: [GLM], last: { "/tmp/res": "aws-only" } });
  await page.getByTestId("folder-input").fill("/tmp/res");
  await expect(page.getByTestId("profile-select")).toContainText("Ollama Cloud first");
  await page.getByTestId("profile-select").click();
  await page.getByRole("option", { name: "Private (this Mac)" }).click();
  await page.getByTestId("open-history").click();
  await page.getByTestId("history-open-/tmp/res").click();
  await page.getByTestId("launch-view-log").click();
  await page.getByTestId("chat-log-resume").click();
  await expect.poll(() => page.evaluate(() => window.__launches.map((l) => l.kind + ":" + l.profile))).toEqual(["resume:"]);
  await expect(page.getByTestId("profile-select")).toContainText("Private (this Mac)");
});

const LOCAL = { id: "local-talk:30b", label: "talk:30b", provider: "ollama-local", routed: true, launchable: true };

test("a local session model shows the memory warning and the queue note", async ({ page }) => {
  await stub(page, { models: [LOCAL] });
  await page.getByTestId("folder-input").fill("/tmp/p");
  await expect(page.getByTestId("profile-memory-warning")).toContainText("together need 41.4 GB");
  await expect(page.getByTestId("profile-queue-note")).toContainText("Runs one request at a time on this Mac");
});
