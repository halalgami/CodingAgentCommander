import { test, expect } from "@playwright/test";

// Phase D Task 13: Providers → Ollama · this Mac.
async function boot(page, state) {
  await page.addInitScript((state) => {
    window.__st = state;
    window.__calls = [];
    window.__handlers = {};
    window.runtime = Object.assign(window.runtime || {}, {
      EventsOnMultiple: (name, cb) => { (window.__handlers[name] ||= []).push(cb); return () => {}; },
      EventsOff: () => {}, EventsEmit: () => {},
    });
    window.__emit = (name, data) => (window.__handlers[name] || []).forEach((cb) => cb(data));
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProviders: async () => [{ type: "ollama-local", defined: true, active: true, apiBase: "", region: "", modelCnt: 0 }],
      KeyStatus: async () => [], Models: async () => window.__rows || [], Config: async () => [],
      ListProfiles: async () => [], HelperStatus: async () => [], LocalLastResult: async () => ({ ok: true, at: 0 }),
      ListSessions: async () => [], ListProjects: async () => [],
      LocalOllamaState: async () => window.__st,
      RefreshLocalOllamaState: async () => { window.__calls.push("refresh"); return window.__st; },
      InstallLocalOllama: async () => { window.__calls.push("install"); },
      CancelLocalOllamaInstall: async () => { window.__calls.push("cancel"); },
      StartLocalOllama: async (r) => { window.__calls.push("start:" + r); if (window.__hangStart) await new Promise(() => {}); window.__st = { ...window.__st, found: true, base: "http://127.0.0.1:11434", version: "0.40.21" }; },
    });
  }, state);
  await page.goto("/?nointro");
  await page.getByTestId("open-providers").click();
}

const sec = (page) => page.getByTestId("provider-ollama-local");

test("your own running Ollama, with no network exposure", async ({ page }) => {
  await boot(page, { found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: [] });
  await expect(sec(page)).toContainText("● running (yours, 127.0.0.1:11434)");
  await expect(page.getByTestId("local-exposed")).toHaveCount(0);
});

test("the exposed warning names the addresses", async ({ page }) => {
  await boot(page, { found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: ["192.168.1.20:11434"] });
  await expect(page.getByTestId("local-exposed")).toContainText("192.168.1.20:11434 (your network)");
});

test("a LAN-only OLLAMA_HOST is explained, never used", async ({ page }) => {
  await boot(page, { found: false, platform: "ok", nonLoopbackHost: "192.168.1.20:11434" });
  await expect(sec(page)).toContainText("listening only on 192.168.1.20:11434");
  await expect(page.getByTestId("local-nonloopback")).toContainText("OLLAMA_HOST=127.0.0.1");
});

test("installed but stopped: Start", async ({ page }) => {
  await boot(page, { found: false, userInstalled: "app", platform: "ok" });
  await page.getByTestId("local-start-btn").click();
  await expect(sec(page)).toContainText("● running (yours");
  expect(await page.evaluate(() => window.__calls)).toContain("start:false");
});

test("not installed: install with progress, log and cancel", async ({ page }) => {
  await boot(page, { found: false, installed: false, canInstall: true, platform: "ok", pinVersion: "0.40.22", pinSize: 193525367 });
  const btn = page.getByTestId("local-install-btn");
  await expect(btn).toHaveText("Install Ollama (193.5 MB)");
  await btn.click();
  const modal = page.getByTestId("local-install");
  await expect(modal).toContainText("193.5 MB");
  await expect(modal).toContainText("checksum");
  await modal.getByTestId("local-install-go").click();
  await page.evaluate(() => {
    window.__emit("local-ollama-install:log", "$ download https://github.com/ollama/ollama/releases/download/v0.40.22/ollama-darwin.tgz");
    window.__emit("local-ollama-install:progress", { phase: "download", Done: 96762683, Total: 193525367 });
  });
  await expect(modal.getByTestId("local-install-progress")).toContainText("96.8 MB of 193.5 MB");
  await expect(modal.getByTestId("local-install-log")).toContainText("$ download");
  await modal.getByTestId("local-install-cancel").click();
  expect(await page.evaluate(() => window.__calls)).toEqual(["install", "cancel"]);
  await page.evaluate(() => window.__emit("local-ollama-install:error", "cancelled"));
  await expect(modal).toContainText("cancelled");
});

test("Intel and Windows say what to do", async ({ page }) => {
  await boot(page, { found: false, platform: "intel" });
  await expect(sec(page)).toContainText("needs an Apple Silicon Mac");
  await expect(page.getByTestId("local-install-btn")).toHaveCount(0);
});

// The models on this Mac are listed where they're added, with a way to manage them.
test("installed models are listed here, with Manage", async ({ page }) => {
  await page.addInitScript(() => { window.__rows = [
    { id: "local-gemma3:4b", label: "gemma3:4b", provider: "ollama-local", routed: true, localRoles: ["helper"], localChecked: true, numCtx: 8192, localSize: 3350272403 },
    { id: "local-x:1b", label: "x:1b", provider: "ollama-local", routed: true, localRoles: [], localChecked: false, numCtx: 8192, localSize: 1e9 },
  ]; });
  await boot(page, { found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: [] });
  const list = page.getByTestId("local-provider-models");
  await expect(list).toContainText("gemma3:4b");
  await expect(list).toContainText("3.4 GB");
  await expect(list).toContainText("Image helper");
  await expect(list).toContainText("Not checked yet");
  await page.getByTestId("local-manage-btn").click();
  await expect(page.getByTestId("drawer-capabilities")).toBeVisible();
  await expect(page.getByTestId("local-models-section")).toBeInViewport();
});

test("no models yet says so", async ({ page }) => {
  await boot(page, { found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: [] });
  await expect(page.getByTestId("local-provider-models")).toContainText("No models on this Mac yet");
});

test("Start shows it's working", async ({ page }) => {
  await page.addInitScript(() => { window.__hangStart = true; });
  await boot(page, { found: false, platform: "ok", userInstalled: "/Applications/Ollama.app", exposed: [] });
  await page.getByTestId("local-start-btn").click();
  await expect(page.getByTestId("local-start-busy")).toContainText("Starting Ollama");
});
