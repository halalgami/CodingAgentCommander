import { test } from "node:test";
import assert from "node:assert/strict";
import { artSrc } from "./loopsrc.js";

const loops = { blend: "oval", slots: { working: { motionId: "lw-m", posterId: "lw-p" } } };
const plain = { id: "v1" };
const moving = { id: "v2", motionId: "v2-m" };

// A state's loop wins (owner, 2026-11-23): a re-imported pack kept an old
// per-still motion that silently played over every loop the owner made.
test("a state's loop wins over a variant's own motion", () => {
  assert.equal(artSrc({ variant: moving, slot: "working", loops, motionAllowed: true }), "/media/pack/lw-m");
});

test("a variant's own motion plays where its state has no loop", () => {
  assert.equal(artSrc({ variant: moving, slot: "idle", loops, motionAllowed: true }), "/media/pack/v2-m");
});

test("a variant without motion plays its state's loop", () => {
  assert.equal(artSrc({ variant: plain, slot: "working", loops, motionAllowed: true }), "/media/pack/lw-m");
});

test("motion not allowed: the state loop shows its poster", () => {
  assert.equal(artSrc({ variant: plain, slot: "working", loops, motionAllowed: false }), "/media/pack/lw-p");
});

test("motion not allowed: a variant with its own motion shows its still", () => {
  assert.equal(artSrc({ variant: moving, slot: "idle", loops, motionAllowed: false }), "/media/pack/v2");
});

test("motion not allowed: a state loop's poster beats a variant's own motion", () => {
  assert.equal(artSrc({ variant: moving, slot: "working", loops, motionAllowed: false }), "/media/pack/lw-p");
});

test("no loop for the slot: the still", () => {
  assert.equal(artSrc({ variant: plain, slot: "idle", loops, motionAllowed: true }), "/media/pack/v1");
  assert.equal(artSrc({ variant: plain, slot: "working", loops: null, motionAllowed: true }), "/media/pack/v1");
});

test("no variant: empty", () => {
  assert.equal(artSrc({ variant: null, slot: "working", loops, motionAllowed: true }), "");
});
