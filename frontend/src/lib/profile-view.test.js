import { test } from "node:test";
import assert from "node:assert/strict";
import { jobLines, leavesChips, validate, blankProfile, duplicateOf, helperModelsFor } from "./profile-view.js";

const base = { imageText: "mac", pdf: "mac", helperOnlyLowText: true, reasoning: "off", awsGuard: true, overrides: [] };
const OLLAMA = { ...base, id: "ollama-first", name: "Ollama Cloud first", imageHelper: { provider: "ollama-cloud", model: "" }, search: "ollama" };
const AWS = { ...base, id: "aws-only", name: "AWS only", imageHelper: { provider: "bedrock", model: "" }, search: "agentcore" };
const PRIVATE = { ...base, id: "private", name: "Private (this Mac)", imageHelper: { provider: "local", model: "" }, search: "off" };
const CATALOG = [{ id: "ollama-kimi-k3", label: "Ollama · kimi-k3", provider: "ollama-cloud", capabilities: ["vision"] }];

test("job lines for the built-ins", () => {
  assert.deepEqual(jobLines(OLLAMA, CATALOG), [
    "Images: text read on this Mac; little-text images described by the best Ollama Cloud vision model",
    "PDFs: this Mac",
    "Web search: Ollama (ollama.com)",
    "Reasoning: off",
  ]);
  assert.deepEqual(jobLines(AWS, CATALOG), [
    "Images: text read on this Mac; little-text images described by the best AWS Bedrock vision model",
    "PDFs: this Mac",
    "Web search: AWS AgentCore",
    "Reasoning: off",
  ]);
  assert.deepEqual(jobLines(PRIVATE, CATALOG), [
    "Images: text read on this Mac; little-text images described by a model on this Mac (needs setup)",
    "PDFs: this Mac",
    "Web search: off",
    "Reasoning: off",
  ]);
});

test("job lines name a chosen helper, every image, guard off", () => {
  const p = { ...OLLAMA, imageHelper: { provider: "ollama-cloud", model: "ollama-kimi-k3" }, helperOnlyLowText: false, awsGuard: false, pdf: "off", reasoning: "follow" };
  assert.deepEqual(jobLines(p, CATALOG), [
    "AWS guard: off",
    "Images: text read on this Mac; every image described by Ollama · kimi-k3",
    "PDFs: off",
    "Web search: Ollama (ollama.com)",
    "Reasoning: follows Claude Code's effort",
  ]);
  const off = { ...base, imageText: "off", imageHelper: { provider: "", model: "" }, search: "off" };
  assert.equal(jobLines(off, CATALOG)[0], "Images: off");
});

test("leaves chips", () => {
  assert.deepEqual(leavesChips(AWS), ["AWS"]);
  assert.deepEqual(leavesChips(OLLAMA), ["Ollama Cloud"]);
  assert.deepEqual(leavesChips(PRIVATE), []);
  assert.deepEqual(leavesChips({ ...AWS, search: "ollama" }), ["AWS", "Ollama Cloud"]);
});

test("validate: name required and unique (case-insensitive)", () => {
  const all = [OLLAMA, AWS, PRIVATE];
  assert.deepEqual(validate({ ...blankProfile(), name: "  " }, all), ["A profile needs a name."]);
  assert.deepEqual(validate({ ...blankProfile(), name: "aws ONLY" }, all), ["A profile named \"AWS only\" already exists."]);
  assert.deepEqual(validate({ ...AWS, id: "mine", name: "Mine" }, all), []);
  // Editing a profile keeps its own name.
  assert.deepEqual(validate({ ...AWS, id: "aws-only" }, all), []);
});

test("blank and duplicate", () => {
  const b = blankProfile();
  assert.equal(b.id, "");
  assert.equal(b.awsGuard, true);
  const d = duplicateOf(AWS);
  assert.equal(d.id, "");
  assert.equal(d.name, "AWS only copy");
  assert.equal(d.search, "agentcore");
  assert.notEqual(d.imageHelper, AWS.imageHelper, "deep copy");
});

test("a local helper reads as on this Mac, and as needing setup only when no model passed", () => {
  const p = { ...base, imageHelper: { provider: "local", model: "" } };
  assert.match(jobLines(p, []).join("\n"), /a model on this Mac \(needs setup\)/);
  const cat = [{ id: "local-eyes:4b", label: "eyes:4b", provider: "ollama-local", localRoles: ["helper"], localChecked: true }];
  const text = jobLines(p, cat).join("\n");
  assert.match(text, /a model on this Mac/);
  assert.doesNotMatch(text, /needs setup/);
  assert.deepEqual(leavesChips(p), []);
});

test("helperModelsFor lists only checked local helpers for 'This Mac'", () => {
  const cat = [
    { id: "local-eyes", provider: "ollama-local", localRoles: ["helper"], localChecked: true },
    { id: "local-talk", provider: "ollama-local", localRoles: ["session"], localChecked: true },
    { id: "local-new", provider: "ollama-local", localRoles: ["helper"], localChecked: false },
    { id: "local-gone", provider: "ollama-local", localRoles: ["helper"], localChecked: true, missing: true },
    { id: "ollama-kimi", provider: "ollama-cloud", capabilities: ["vision"] },
    { id: "ollama-glm", provider: "ollama-cloud", capabilities: [] },
  ];
  assert.deepEqual(helperModelsFor("local", cat).map((m) => m.id), ["local-eyes"]);
  assert.deepEqual(helperModelsFor("ollama-cloud", cat).map((m) => m.id), ["ollama-kimi"]);
  assert.deepEqual(helperModelsFor("", cat), []);
});
