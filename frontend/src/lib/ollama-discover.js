// Pure helpers for the Models drawer's Ollama section: how a discovered row is
// shown, and the warning before launching a model Ollama no longer lists.

// contextBadge renders a window as "1M", "262k", "131k" (thousands rounded
// down; M from 1,000,000 up). Empty for an unknown window.
function contextBadge(n) {
  if (!n || n <= 0) return "";
  if (n >= 1_000_000) return `${Math.floor(n / 1_000_000)}M`;
  return `${Math.floor(n / 1000)}k`;
}

// discoverRowState says how one discovered Ollama model is shown.
// Unknown capabilities (Ollama didn't say) are never treated as missing.
export function discoverRowState(model, catalogUpstreams) {
  const caps = model?.capabilities || [];
  const known = caps.length > 0;
  const disabled = known && !caps.includes("tools");
  const badges = [];
  if (caps.includes("thinking")) badges.push("thinking");
  if (caps.includes("vision")) badges.push("vision");
  const ctx = contextBadge(model?.contextLength);
  if (ctx) badges.push(ctx);
  return {
    disabled,
    reason: disabled ? "No tool support — Claude Code needs tools" : "",
    badges,
    added: (catalogUpstreams || []).includes(model?.upstream),
  };
}

// retiredLaunchWarning returns the launch-panel warning for a catalog model
// Ollama didn't list at the last complete Discover, or null.
export function retiredLaunchWarning(model) {
  if (!model || model.provider !== "ollama-cloud" || !model.retired) return null;
  return `Ollama didn't list ${model.label} at the last Discover. It has probably been retired.`;
}
