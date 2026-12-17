import { test } from "node:test";
import assert from "node:assert/strict";
import { localStartKind } from "./local-start.js";

test("localStartKind reads Go's typed error", () => {
  assert.equal(localStartKind("local-needs-start:app"), "app");
  assert.equal(localStartKind(new Error("local-needs-start:cli")), "cli");
  assert.equal(localStartKind("Error: local-needs-start:app"), "app");
  assert.equal(localStartKind("model needs key"), "");
  assert.equal(localStartKind(null), "");
  assert.equal(localStartKind("local-needs-start:evil"), "");
});
