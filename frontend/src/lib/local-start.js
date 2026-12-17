// Go answers a launch, swap, rooms start or doc helper run that needs the
// user's own Ollama started with the typed error "local-needs-start:<app|cli>"
// (Phase D: ask the first time, then "Don't ask again"). Pure, node-testable.
export function localStartKind(e) {
  const s = String(e?.message ?? e ?? "");
  const m = s.match(/local-needs-start:(app|cli)\b/);
  return m ? m[1] : "";
}
