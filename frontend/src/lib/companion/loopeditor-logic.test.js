import { test } from "node:test";
import assert from "node:assert/strict";
import { clampWindow, outputInfo, debounce, candidateLabel } from "./loopeditor-logic.js";

test("clampWindow keeps at least 1.5 s of output", () => {
  assert.deepEqual(clampWindow(10, 20, 24, 1, 500), { in: 10, out: 46 });
});

test("clampWindow keeps at most 5 s of output", () => {
  assert.deepEqual(clampWindow(10, 200, 24, 1, 500), { in: 10, out: 130 });
});

test("half speed halves the frames allowed", () => {
  assert.deepEqual(clampWindow(10, 200, 24, 0.5, 500), { in: 10, out: 70 });
});

test("in never goes below frame 1", () => {
  assert.deepEqual(clampWindow(0, 60, 24, 1, 500), { in: 1, out: 60 });
});

test("near the clip's end the window slides back instead of overflowing", () => {
  // 121 frames: the last usable out is 120.
  assert.deepEqual(clampWindow(100, 140, 24, 1, 121), { in: 80, out: 120 });
});

test("outputInfo formats frames, fps, size and MB", () => {
  assert.equal(outputInfo({ frames: 48, fps: 24, w: 480, h: 864, bytes: 1048576 }),
    "48 frames · 24 fps · 480×864 · 1.0 MB");
  assert.equal(outputInfo(null), "");
});

test("candidateLabel names rank, window and rating", () => {
  assert.equal(candidateLabel({ inS: 0.7083, outS: 3.0833, rating: "ok" }, 0), "#1 0.71–3.08 s · OK");
});

test("debounce calls once with the last arguments", async () => {
  const calls = [];
  const d = debounce((x) => calls.push(x), 20);
  d(1); d(2); d(3);
  await new Promise((r) => setTimeout(r, 50));
  assert.deepEqual(calls, [3]);
});
