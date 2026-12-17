import { test } from "node:test";
import assert from "node:assert/strict";
import { fmtGB, fmtETA, exposedText, fitText, localStatus, checkStepText, failLines, contextLabel } from "./local-models.js";

test("fmtGB is decimal with one place", () => {
  assert.equal(fmtGB(5027785568), "5.0 GB");
  assert.equal(fmtGB(193525367), "193.5 MB");
  assert.equal(fmtGB(30150672384), "30.2 GB");
  assert.equal(fmtGB(0), "0 MB");
});

test("fmtETA reads Go durations (nanoseconds)", () => {
  assert.equal(fmtETA(0), "");
  assert.equal(fmtETA(12e9), "12 s left");
  assert.equal(fmtETA(185e9), "about 4 min left");
  assert.equal(fmtETA(2 * 3600e9), "about 2 h left");
});

test("exposedText names every address it was given", () => {
  assert.equal(exposedText([]), "");
  assert.equal(exposedText(["192.168.1.20:11434"]),
    "Your Ollama also answers on 192.168.1.20:11434 (your network). Commander only uses 127.0.0.1, but other devices on the network can reach it. Set OLLAMA_HOST=127.0.0.1 to close it.");
  assert.match(exposedText(["192.168.1.20:11434", "[fe80::1%en0]:11434"]), /on 192\.168\.1\.20:11434 and \[fe80::1%en0\]:11434 \(your network\)/);
});

test("fitText covers fits, too big, unknown and Intel", () => {
  assert.equal(fitText({ known: true, fits: true, need: 5_500_000_000, budget: 30_150_672_384, platform: "ok" }),
    "Fits: needs 5.5 GB of about 30.2 GB this Mac allows for models.");
  assert.equal(fitText({ known: true, fits: false, need: 41_400_000_000, budget: 30_150_672_384, platform: "ok" }),
    "Too big for this Mac: needs 41.4 GB; about 30.2 GB is available for models.");
  assert.match(fitText({ known: false, platform: "ok" }), /^Fit unknown/);
  assert.equal(fitText({ known: true, fits: false, platform: "intel" }), "Needs an Apple Silicon Mac.");
});

test("localStatus describes each runtime state", () => {
  assert.deepEqual(localStatus({ found: true, managed: false, base: "http://127.0.0.1:11434", platform: "ok" }),
    { text: "● running (yours, 127.0.0.1:11434)", ok: true, action: "" });
  assert.deepEqual(localStatus({ found: true, managed: true, version: "0.40.22", base: "http://127.0.0.1:11500", platform: "ok" }),
    { text: "● managed by Commander, v0.40.22", ok: true, action: "" });
  assert.deepEqual(localStatus({ found: false, userInstalled: "app", platform: "ok" }), { text: "installed, not running", ok: false, action: "start" });
  assert.deepEqual(localStatus({ found: false, installed: false, canInstall: true, pinSize: 193525367, platform: "ok" }),
    { text: "not installed", ok: false, action: "install" });
  assert.deepEqual(localStatus({ found: true, tooOld: true, version: "0.11.0", minVersion: "0.12.0", platform: "ok" }),
    { text: "Ollama 0.11.0 is too old (needs 0.12.0 or later); update it", ok: false, action: "" });
  assert.deepEqual(localStatus({ found: false, platform: "intel" }), { text: "needs an Apple Silicon Mac", ok: false, action: "" });
  assert.deepEqual(localStatus({ found: false, installed: false, canInstall: false, platform: "other" }),
    { text: "not installed: install Ollama from ollama.com", ok: false, action: "" });
  assert.deepEqual(localStatus({ found: false, nonLoopbackHost: "192.168.1.20:11434", platform: "ok" }),
    { text: "listening only on 192.168.1.20:11434", ok: false, action: "" });
});

test("checkStepText names each step of a check", () => {
  assert.equal(checkStepText(null), "Checking what it can do…");
  assert.equal(checkStepText({ step: "proxy", n: 0, of: 2 }), "Getting ready to test…");
  assert.equal(checkStepText({ step: "tools", n: 1, of: 2 }), "Loading the model and checking tool calls (1 of 2)…");
  assert.equal(checkStepText({ step: "vision", n: 2, of: 2 }), "Reading the test image (2 of 2)…");
  assert.equal(checkStepText({ step: "vision", n: 1, of: 1 }), "Loading the model and reading the test image…");
});

test("failLines says what the model can't do and why", () => {
  assert.deepEqual(failLines("installed with 8192 tokens of context; sessions need 65536; didn't read the test image"), [
    "It can't run sessions: it's set up with room for 8,192 tokens, and sessions need 65,536.",
    "It can't describe images: it didn't read the test image.",
  ]);
  assert.deepEqual(failLines("trained for 40960 tokens; sessions need 65536"), ["It can't run sessions: it was trained for 40,960 tokens, and sessions need 65,536."]);
  assert.deepEqual(failLines("no tool calls"), ["It can't run sessions: it didn't use a tool when asked to."]);
  assert.deepEqual(failLines("something odd"), ["Something odd."]);
  assert.deepEqual(failLines(""), []);
});

test("contextLabel names what each size is good for", () => {
  assert.equal(contextLabel({ tokens: 65536, need: 12.3e9, fits: true }, true), "65,536 tokens · 12.3 GB · sessions");
  assert.equal(contextLabel({ tokens: 8192, need: 7e9, fits: true }, true), "8,192 tokens · 7.0 GB · image helper only");
  assert.equal(contextLabel({ tokens: 8192, need: 7e9, fits: true }, false), "8,192 tokens · 7.0 GB · too small to use");
  assert.equal(contextLabel({ tokens: 131072, need: 40e9, fits: false }, true), "131,072 tokens · 40.0 GB · sessions · too big for this Mac");
});
