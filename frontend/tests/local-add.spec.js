import { test, expect } from "@playwright/test";

// Phase D Task 14: Add a local model — sources, fit, install with progress,
// then the check that decides where it may be used.
const FIT = (ctx, tok) => ({
  known: true, platform: "ok", budget: 30150672384, diskOk: true, diskNeed: 7_400_000_000, diskFree: 88_000_000_000,
  need: ctx === 131072 ? 18_000_000_000 : 8_000_000_000, fits: true, size: tok === "t-lib" ? 3350272403 : 6186815904, vision: true,
  defaultSession: 131072, defaultHelper: 8192, token: "t-q4", ctx,
  contexts: [8192, 16384, 32768, 65536, 131072].map((t) => ({ tokens: t, need: 6e9 + t * 90000, fits: t <= 131072 })),
});

async function boot(page, opts = {}) {
  await page.addInitScript((opts) => {
    window.__calls = [];
    window.__handlers = {};
    window.runtime = Object.assign(window.runtime || {}, {
      EventsOnMultiple: (name, cb) => { (window.__handlers[name] ||= []).push(cb); return () => {}; },
      EventsOff: () => {}, EventsEmit: () => {},
    });
    window.__emit = (name, data) => (window.__handlers[name] || []).forEach((cb) => cb(data));
    const rec = (n, a) => window.__calls.push([n, ...a]);
    window.go = window.go || {};
    window.go.main = window.go.main || {};
    window.go.main.App = Object.assign(window.go.main.App || {}, {
      ListProviders: async () => [{ type: "ollama-local", defined: true, active: true, apiBase: "", region: "", modelCnt: 0 }],
      KeyStatus: async () => [], Models: async () => [], Config: async () => [], ListSessions: async () => [], ListProjects: async () => [],
      LocalOllamaState: async () => ({ found: true, base: "http://127.0.0.1:11434", version: "0.40.21", platform: "ok", exposed: [] }),
      LocalCandidates: async (source, q) => {
        rec("LocalCandidates", [source, q]);
        if (window.__hangList) return new Promise(() => {});
        if (source === "recommended") return window.__rec || [];
        if (source === "library") {
          if (q === "nope:1b") throw "Ollama's library has no model called \"nope:1b\"";
          return [{ token: "t-lib", name: "gemma3:4b", source: "library:gemma3:4b", size: 3350272403, vision: true }];
        }
        if (source === "hf-search") return [{ name: "o/r-GGUF", source: "hf-repo", downloads: 42, updated: 1764460800, gated: false }];
        if (source === "hf") return [
          { token: "t-q4", name: "hf.co/o/r-GGUF:Q4_K_M", source: "hf:o/r-GGUF:Q4_K_M", size: 6186815904, license: "apache-2.0", downloads: 42, updated: 1764460800, vision: true },
          { token: "t-gated", name: "hf.co/o/g-GGUF:Q4_K_M", size: 5e9, gated: true },
          { token: "t-split", name: "hf.co/o/r-GGUF:BF16", size: 16e9, split: true },
        ];
        return [];
      },
      LocalFit: async (tok, ctx) => { rec("LocalFit", [tok, ctx]); if (window.__hangFit) return new Promise(() => {}); return window.__fit(ctx, tok); },
      InstallLocalModel: async (tok, ctx) => { rec("InstallLocalModel", [tok, ctx]); },
      CancelLocalModel: async () => rec("CancelLocalModel", []),
      QualifyLocalModel: async (id) => {
        rec("QualifyLocalModel", [id]);
        if (window.__qualifyHang) return new Promise((_, rej) => { window.__rejectQualify = rej; });
        return window.__qualify || { roles: ["session", "helper"], fail: "", offerRemove: false };
      },
      CancelQualifyLocalModel: async () => { rec("CancelQualifyLocalModel", []); window.__rejectQualify?.("the check was cancelled; the model wasn't marked either way"); },
      RemoveLocalModel: async (id, force) => { rec("RemoveLocalModel", [id, force]); if (window.__hangRemove) return new Promise(() => {}); return { removed: true, freed: 6186815904 }; },
      LitellmRuntimeStatus: async () => ({ installed: false, canInstall: true, python: "/usr/bin/python3" }),
    });
  }, opts);
  await page.addInitScript((fitSrc) => { window.__fit = eval(fitSrc); }, FIT.toString());
  await page.goto("/?nointro");
  await page.getByTestId("open-providers").click();
  await page.getByTestId("local-add-btn").click();
}

const modal = (page) => page.getByTestId("local-add");

test("Hugging Face: search, repo, quant, context, then the exact install size", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-tab-hf").click();
  await modal(page).getByTestId("local-hf-query").fill("qwen vl");
  await modal(page).getByTestId("local-hf-go").click();
  await modal(page).getByTestId("local-repo-o/r-GGUF").click();
  await expect(modal(page).getByTestId("local-cand-hf.co/o/r-GGUF:Q4_K_M")).toContainText("6.2 GB");
  await expect(modal(page).getByTestId("local-cand-hf.co/o/r-GGUF:Q4_K_M")).toContainText("apache-2.0");
  await modal(page).getByTestId("local-cand-hf.co/o/r-GGUF:Q4_K_M").click();
  await expect(modal(page).getByTestId("local-fit")).toContainText("Fits: needs 18.0 GB");
  await expect(modal(page).getByTestId("local-vision")).toContainText("Reads images: yes");
  await modal(page).getByTestId("local-ctx").selectOption("65536");
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "LocalFit").map((c) => c[1]))).toContain("t-q4");
  const fitCtxs = await page.evaluate(() => window.__calls.filter((c) => c[0] === "LocalFit").map((c) => c[2]));
  expect(fitCtxs).toContain(65536);
  await expect(modal(page).getByTestId("local-install-model")).toHaveText("Install (6.2 GB)");
  await expect(modal(page).getByTestId("local-verify-note")).toContainText("checked by Ollama itself");
});

test("gated and split quants can't be installed", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-tab-hf").click();
  await modal(page).getByTestId("local-hf-query").fill("o/r-GGUF");
  await modal(page).getByTestId("local-hf-go").click();
  await expect(modal(page).getByTestId("local-cand-hf.co/o/g-GGUF:Q4_K_M")).toContainText("Gated");
  await expect(modal(page).getByTestId("local-cand-hf.co/o/g-GGUF:Q4_K_M")).toBeDisabled();
  await expect(modal(page).getByTestId("local-cand-hf.co/o/r-GGUF:BF16")).toContainText("Split files");
  await expect(modal(page).getByTestId("local-cand-hf.co/o/r-GGUF:BF16")).toBeDisabled();
});

test("library: unknown name shows the error", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("nope:1b");
  await modal(page).getByTestId("local-lib-go").click();
  await expect(modal(page).getByTestId("local-add-error")).toContainText("no model called");
});

test("install: progress, cancel note, then the check and its roles", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:progress", { done: 1675136201, total: 3350272403, bytesPerSec: 50e6, eta: 33e9, status: "pulling" }));
  await expect(modal(page).getByTestId("local-pull-progress")).toContainText("1.7 GB of 3.4 GB");
  await expect(modal(page).getByTestId("local-pull-progress")).toContainText("33 s left");
  await expect(modal(page)).toContainText("Cancelling keeps what's downloaded; installing again resumes where it stopped");
  await page.evaluate(() => window.__emit("local-model:done", "local-gemma3:4b"));
  await expect(modal(page).getByTestId("local-roles")).toContainText("Sessions");
  await expect(modal(page).getByTestId("local-roles")).toContainText("Image helper");
  const names = await page.evaluate(() => window.__calls.map((c) => c[0]));
  expect(names).toContain("QualifyLocalModel");
});

test("a model that passes nothing is offered for removal with the space freed", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__qualify = { roles: [], fail: "no tool calls", offerRemove: true }; });
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:done", "local-gemma3:4b"));
  await expect(modal(page).getByTestId("local-fail")).toContainText("It can't run sessions: it didn't use a tool when asked to.");
  await expect(modal(page).getByTestId("local-remove-failed")).toHaveText("Remove and free 3.4 GB");
  await expect(modal(page).getByTestId("local-add-close")).toHaveText("Keep it");
});

test("a missing model proxy is offered first", async ({ page }) => {
  await boot(page);
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:error", "needs-litellm"));
  await expect(modal(page).getByTestId("local-needs-litellm")).toContainText("Commander needs one more component, LiteLLM");
});

test("a running check can be cancelled", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__qualifyHang = true; });
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:done", "local-gemma3:4b"));
  await expect(modal(page).getByTestId("local-checking")).toBeVisible();
  await modal(page).getByTestId("local-check-cancel").click();
  await expect(modal(page)).toContainText("cancelled");
  await modal(page).getByTestId("local-add-close").click();
  await expect(modal(page)).toHaveCount(0);
});

// The click must reach Go with the picked model and the chosen context, and a
// refusal must stay on screen (a click that seemed to do nothing, live).
test("Install from Recommended calls Go with the token and context; a refusal shows", async ({ page }) => {
  await page.addInitScript(() => { window.__rec = [{ token: "t-lib", name: "gemma3:4b", source: "library:gemma3:4b", size: 3350272403, vision: true, role: "helper", why: "reads images" }]; });
  await boot(page);
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await expect(modal(page).getByTestId("local-install-model")).toBeEnabled();
  await modal(page).getByTestId("local-install-model").click();
  await expect.poll(() => page.evaluate(() => window.__calls.filter((c) => c[0] === "InstallLocalModel").map((c) => c.slice(1).join(":")))).toEqual(["t-lib:131072"]);
  await expect(modal(page).getByTestId("local-pull-progress")).toContainText("Starting the download");
  await page.evaluate(() => window.__emit("local-model:error", "a model install is already running"));
  await expect(modal(page).getByTestId("local-add-error")).toContainText("a model install is already running");
  await expect(modal(page).getByTestId("local-install-model")).toBeVisible();
});

// Every wait shows it's working: a spinner and what it's waiting on.
test("waits show a busy line: list, details, download start, finishing", async ({ page }) => {
  await page.addInitScript(() => { window.__hangList = true; });
  await boot(page);
  await expect(modal(page).getByTestId("local-list-busy")).toContainText("Loading recommendations");
  await page.evaluate(() => { window.__hangList = false; window.__hangFit = true; });
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await expect(modal(page).getByTestId("local-fit-busy")).toContainText("Reading the model's details");
  await page.evaluate(() => { window.__hangFit = false; });
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await expect(modal(page).getByTestId("local-fit-busy")).toHaveCount(0);
  await modal(page).getByTestId("local-install-model").click();
  await expect(modal(page).getByTestId("local-pull-busy")).toContainText("Starting the download");
  expect(await modal(page).getByTestId("local-pull-bar").getAttribute("value")).toBeNull();
  await page.evaluate(() => window.__emit("local-model:progress", { done: 3350272403, total: 3350272403, status: "verifying sha256 digest" }));
  await expect(modal(page).getByTestId("local-finish-busy")).toContainText("verifying");
});

test("the check names its step and counts seconds", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__qualifyHang = true; });
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:done", "local-gemma3:4b"));
  const busy = modal(page).getByTestId("local-check-busy");
  await expect(busy).toContainText("Checking what it can do");
  await page.evaluate(() => window.__emit("local-model:check-step", { id: "local-gemma3:4b", step: "proxy", n: 0, of: 2 }));
  await expect(busy).toContainText("Getting ready to test");
  await page.evaluate(() => window.__emit("local-model:check-step", { id: "local-other", step: "vision", n: 2, of: 2 }));
  await expect(busy).toContainText("Getting ready to test");
  await page.evaluate(() => window.__emit("local-model:check-step", { id: "local-gemma3:4b", step: "tools", n: 1, of: 2 }));
  await expect(busy).toContainText("Loading the model and checking tool calls (1 of 2)");
  await page.evaluate(() => window.__emit("local-model:check-step", { id: "local-gemma3:4b", step: "vision", n: 2, of: 2 }));
  await expect(busy).toContainText("Reading the test image (2 of 2)");
  await expect(modal(page).getByTestId("local-check-busy-secs")).toBeVisible({ timeout: 3000 });
});

test("removing a failed model shows it's working", async ({ page }) => {
  await boot(page);
  await page.evaluate(() => { window.__qualify = { roles: [], fail: "no tool calls", offerRemove: true }; window.__hangRemove = true; });
  await modal(page).getByTestId("local-tab-library").click();
  await modal(page).getByTestId("local-lib-name").fill("gemma3:4b");
  await modal(page).getByTestId("local-lib-go").click();
  await modal(page).getByTestId("local-cand-gemma3:4b").click();
  await modal(page).getByTestId("local-install-model").click();
  await page.evaluate(() => window.__emit("local-model:done", "local-gemma3:4b"));
  await modal(page).getByTestId("local-remove-failed").click();
  await expect(modal(page).getByTestId("local-remove-busy")).toContainText("Removing");
});
