// Parses the pre-launch check's blocked result out of a Wails error. Pure and
// node-testable, and deliberately NOT in stores.svelte.js: that file has a
// public-override copy, so logic added there has to be added twice.
//
// Go returns a PreflightError (preflight.go) whose string form is
// "preflight:" + JSON; Wails rejects the binding's promise with that string.

const PREFIX = "preflight:";

export function parsePreflight(e) {
  const s = typeof e === "string" ? e : e instanceof Error ? e.message : "";
  if (!s.startsWith(PREFIX)) return null;
  try {
    const p = JSON.parse(s.slice(PREFIX.length));
    return p && typeof p.kind === "string" && typeof p.modelID === "string" ? p : null;
  } catch {
    return null;
  }
}
