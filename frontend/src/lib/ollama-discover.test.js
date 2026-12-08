import { test } from "node:test";
import assert from "node:assert/strict";
import { discoverRowState, retiredLaunchWarning } from "./ollama-discover.js";

const glm = { upstream: "ollama_chat/glm-5.3", capabilities: ["completion", "thinking", "tools"], contextLength: 1048576 };
const kimi = { upstream: "ollama_chat/kimi-k3", capabilities: ["vision", "thinking", "completion", "tools"], contextLength: 262144 };
const clef = { upstream: "ollama_chat/clef:27b", capabilities: ["decision", "vision"], contextLength: 65536 };
const bare = { upstream: "ollama_chat/mystery" };

test("a model without tools is disabled with the reason", () => {
  const s = discoverRowState(clef, []);
  assert.equal(s.disabled, true);
  assert.equal(s.reason, "No tool support — Claude Code needs tools");
});

test("unknown capabilities are not treated as missing", () => {
  const s = discoverRowState(bare, []);
  assert.equal(s.disabled, false);
  assert.deepEqual(s.badges, []);
});

test("badges: thinking, vision, context", () => {
  assert.deepEqual(discoverRowState(glm, []).badges, ["thinking", "1M"]);
  assert.deepEqual(discoverRowState(kimi, []).badges, ["thinking", "vision", "262k"]);
  assert.deepEqual(discoverRowState({ ...glm, contextLength: 131072 }, []).badges, ["thinking", "131k"]);
});

test("added when the upstream is already in the catalog", () => {
  assert.equal(discoverRowState(glm, ["ollama_chat/glm-5.3"]).added, true);
  assert.equal(discoverRowState(kimi, ["ollama_chat/glm-5.3"]).added, false);
});

test("retired launch warning only for retired Ollama models", () => {
  assert.equal(retiredLaunchWarning({ provider: "ollama-cloud", label: "Ollama · minimax-m2.7", retired: true }),
    "Ollama didn't list Ollama · minimax-m2.7 at the last Discover. It has probably been retired.");
  assert.equal(retiredLaunchWarning({ provider: "ollama-cloud", label: "Ollama · glm-5.3", retired: false }), null);
  assert.equal(retiredLaunchWarning({ provider: "bedrock", label: "x", retired: true }), null);
  assert.equal(retiredLaunchWarning(undefined), null);
});
