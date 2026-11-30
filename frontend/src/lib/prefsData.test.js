import { test } from "node:test";
import assert from "node:assert/strict";
import { DEFAULTS, loadPrefs, savePrefs } from "./prefsData.js";

function fakeStorage() {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)) };
}

function mem() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, v),
  };
}

test("empty storage yields defaults", () => {
  assert.deepEqual(loadPrefs(fakeStorage()), DEFAULTS);
});

test("save + load round-trips", () => {
  const s = fakeStorage();
  savePrefs({ ...DEFAULTS, fontSize: 16 }, s);
  assert.equal(loadPrefs(s).fontSize, 16);
});

test("corrupt json yields defaults", () => {
  const s = fakeStorage();
  s.setItem("commander.prefs.v2", "{nope");
  assert.deepEqual(loadPrefs(s), DEFAULTS);
});

test("wrong-typed and unknown keys are dropped", () => {
  const s = fakeStorage();
  s.setItem("commander.prefs.v2", JSON.stringify({ fontSize: "huge", evil: 1, uiScale: 110 }));
  const p = loadPrefs(s);
  assert.equal(p.fontSize, DEFAULTS.fontSize);
  assert.equal(p.uiScale, 110);
  assert.equal("evil" in p, false);
});

test("defaults are the spec values", () => {
  assert.deepEqual(DEFAULTS, {
    fontSize: 13, scrollback: 5000, maxCols: 0, uiScale: 100, sidebarW: 300,
    rcAutoEnable: false, ambientMotion: true, scanlines: false, noticeSeconds: 6,
    // 0 = size the lower band from the column, the behaviour before it was
    // adjustable. Only a drag makes it fixed.
    dockH: 0,
    collapsedProviders: [],
    // Dashboard (phase 4).
    dashMode: "triage", dashRiverWindow: 10, dashMotion: true,
    // Rooms UX 1.5a: docked panel width.
    roomPanelW: 360,
    docPins: {}, docHelperModel: "", docHelperOpen: true,
  });
});

test("v1 payload migrates: default 120 cap becomes unlimited", () => {
  const s = fakeStorage();
  s.setItem("commander.prefs.v1", JSON.stringify({ ...DEFAULTS, maxCols: 120, fontSize: 15 }));
  const p = loadPrefs(s);
  assert.equal(p.maxCols, 0);
  assert.equal(p.fontSize, 15);
});

test("v1 payload keeps a non-default cap", () => {
  const s = fakeStorage();
  s.setItem("commander.prefs.v1", JSON.stringify({ ...DEFAULTS, maxCols: 140 }));
  assert.equal(loadPrefs(s).maxCols, 140);
});

test("v2 explicit 120 cap persists", () => {
  const s = fakeStorage();
  s.setItem("commander.prefs.v2", JSON.stringify({ ...DEFAULTS, maxCols: 120 }));
  assert.equal(loadPrefs(s).maxCols, 120);
});

test("the region prefs default to ambient motion on and scanlines off", () => {
  // Scanlines existed to make a near-invisible ghost read as intentional. On an
  // opaque panel showing real art they are a style choice, so they are off
  // unless asked for (spec §4.2).
  assert.equal(DEFAULTS.ambientMotion, true);
  assert.equal(DEFAULTS.scanlines, false);
});

test("the region prefs round-trip through save and load", () => {
  const s = fakeStorage();
  savePrefs({ ...DEFAULTS, ambientMotion: false, scanlines: true }, s);
  const out = loadPrefs(s);
  assert.equal(out.ambientMotion, false);
  assert.equal(out.scanlines, true);
});

test("no pref key names the overlay vocabulary, or it trips the export grep gate", () => {
  // Fragments are concatenated so this assertion itself never spells out a
  // banned word contiguously — export-public.sh's grep gate scans raw source
  // text (see scripts/export-public.sh), and this file is neither deleted nor
  // overridden for the public mirror, so it ships as-is.
  //
  // The gate's vocabulary is narrower than it used to be: "companion" and
  // "bubbles" are published deliberately (the sidebar companion and pack
  // generator now ship in the mirror) and are no longer gate terms. Only the
  // three terms below — the native overlay's model format and bundled model,
  // spelled out nowhere in this comment for the same reason the assertion
  // below is fragmented — are still checked here.
  const forbidden = ["v" + "rm", "wai" + "fu", "va" + "fae"];
  const pattern = new RegExp(forbidden.join("|"), "i");
  for (const k of Object.keys(DEFAULTS)) {
    assert.ok(!pattern.test(k), `pref key ${k} is not neutral`);
  }
});

test("noticeSeconds has a default so setPref does not silently drop it", () => {
  assert.equal(typeof DEFAULTS.noticeSeconds, "number");
  assert.ok(DEFAULTS.noticeSeconds >= 2 && DEFAULTS.noticeSeconds <= 15);
});

test("collapsedProviders round-trips", () => {
  const store = mem();
  savePrefs({ ...DEFAULTS, collapsedProviders: ["ollama-cloud"] }, store);
  assert.deepEqual(loadPrefs(store).collapsedProviders, ["ollama-cloud"]);
});

// typeof null === "object" and typeof {} === "object", so the generic typeof
// check in loadPrefs would let both through and the grouping code would then
// call .includes() on a non-array.
test("a corrupt collapsedProviders falls back to the default", () => {
  for (const bad of [null, { a: 1 }, "ollama-cloud", 7]) {
    const store = mem();
    store.setItem("commander.prefs.v2", JSON.stringify({ ...DEFAULTS, collapsedProviders: bad }));
    assert.deepEqual(loadPrefs(store).collapsedProviders, []);
  }
});

test("non-string entries are dropped rather than poisoning the list", () => {
  const store = mem();
  store.setItem("commander.prefs.v2", JSON.stringify({ collapsedProviders: ["ok", 5, null] }));
  assert.deepEqual(loadPrefs(store).collapsedProviders, ["ok"]);
});

test("loadPrefs never hands out the shared DEFAULTS array", () => {
  const a = loadPrefs(fakeStorage());
  assert.notEqual(a.collapsedProviders, DEFAULTS.collapsedProviders);
  a.collapsedProviders.push("x");
  assert.deepEqual(DEFAULTS.collapsedProviders, []);
  assert.deepEqual(loadPrefs(fakeStorage()).collapsedProviders, []);
});
