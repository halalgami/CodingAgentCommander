// Pure helpers for the Capabilities drawer and profile editor: how a profile
// reads in one line per job, which chips say what leaves the Mac, and editor
// validation. Mirrors internal/profile's rules for the editor preview; the
// authoritative per-model summary comes from ProfileSummary.

const PROVIDER_NAMES = { "ollama-cloud": "Ollama Cloud", bedrock: "AWS Bedrock", local: "this Mac" };
const WHERE = { "ollama-cloud": "Ollama Cloud", bedrock: "AWS" };

function helperText(h, catalog) {
  if (h?.model) {
    const m = (catalog || []).find((x) => x.id === h.model);
    return m ? m.label : h.model;
  }
  if (h?.provider === "local") return "a model on this Mac (needs setup)";
  return `the best ${PROVIDER_NAMES[h?.provider] || h?.provider} vision model`;
}

// jobLines is one line per job, in the editor's order.
export function jobLines(p, catalog) {
  const lines = [];
  if (!p.awsGuard) lines.push("AWS guard: off");
  const helper = p.imageHelper?.provider ? helperText(p.imageHelper, catalog) : "";
  if (p.imageText !== "mac" && !helper) lines.push("Images: off");
  else {
    const which = p.helperOnlyLowText && p.imageText === "mac" ? "little-text images" : "every image";
    const parts = [];
    if (p.imageText === "mac") parts.push("text read on this Mac");
    if (helper) parts.push(`${which} described by ${helper}`);
    lines.push("Images: " + parts.join("; "));
  }
  lines.push("PDFs: " + (p.pdf === "mac" ? "this Mac" : "off"));
  lines.push("Web search: " + ({ ollama: "Ollama (ollama.com)", agentcore: "AWS AgentCore" }[p.search] || "off"));
  lines.push("Reasoning: " + (p.reasoning === "follow" ? "follows Claude Code's effort" : "off"));
  return lines;
}

// leavesChips names who receives content beyond the session's own model.
export function leavesChips(p) {
  const out = [];
  const add = (x) => { if (x && !out.includes(x)) out.push(x); };
  add(WHERE[p.imageHelper?.provider]);
  if (p.search === "agentcore") add("AWS");
  if (p.search === "ollama") add("Ollama Cloud");
  return out;
}

// validate returns the editor's error messages (empty when savable).
export function validate(p, all) {
  const name = (p.name || "").trim();
  if (!name) return ["A profile needs a name."];
  const clash = (all || []).find((q) => q.id !== p.id && q.name.toLowerCase() === name.toLowerCase());
  return clash ? [`A profile named "${clash.name}" already exists.`] : [];
}

// blankProfile is "+ New profile": local reading on, search off, guard on.
export function blankProfile() {
  return {
    id: "", name: "", imageText: "mac", imageHelper: { provider: "", model: "" }, helperOnlyLowText: true,
    pdf: "mac", search: "off", reasoning: "off", awsGuard: true, overrides: [],
  };
}

// duplicateOf copies a profile as a new, unsaved one.
export function duplicateOf(p) {
  const c = JSON.parse(JSON.stringify(p));
  c.id = "";
  c.name = `${p.name} copy`;
  c.overrides = c.overrides || [];
  return c;
}
