import { test } from "node:test";
import assert from "node:assert/strict";
import { parsePreflight } from "./preflight.js";

const payload = { modelID: "ollama-glm-5.3", kind: "billing", title: "Out of credit.", detail: "Payment required", status: 402 };

test("parses a Wails error string carrying the preflight payload", () => {
  assert.deepEqual(parsePreflight("preflight:" + JSON.stringify(payload)), payload);
});

test("accepts an Error object, whose message carries the string", () => {
  assert.deepEqual(parsePreflight(new Error("preflight:" + JSON.stringify(payload))), payload);
});

test("anything else is not a preflight block", () => {
  for (const e of ["could not launch x: boom", "preflight:not json", "preflight:{}", null, undefined, 42]) {
    assert.equal(parsePreflight(e), null, String(e));
  }
});
