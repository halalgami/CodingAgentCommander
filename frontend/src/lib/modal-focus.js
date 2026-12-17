// modalFocus: a Svelte action for the local-model windows (review 2026-12-15).
// On open it moves focus into the window (an element marked data-autofocus,
// else the first control), keeps Tab inside, closes on Escape, and gives
// focus back on close. When a phase change removes the focused button, focus
// lands on <body>; Escape still closes from there (window listener), and
// refocus() puts focus back on the window's main button.
const FOCUSABLE = "input, button, select, textarea, [tabindex]:not([tabindex='-1'])";

export function firstFocusable(node) {
  return node.querySelector("[data-autofocus]:not([disabled])") ||
    [...node.querySelectorAll(FOCUSABLE)].find((n) => !n.disabled) || node;
}

export function modalFocus(node, opts = {}) {
  let onEscape = opts.onEscape;
  const prev = document.activeElement;
  queueMicrotask(() => firstFocusable(node).focus());
  function onkeydown(e) {
    if (e.key === "Escape") { e.stopPropagation(); onEscape?.(); return; }
    if (e.key !== "Tab") return;
    const els = [...node.querySelectorAll(FOCUSABLE)].filter((n) => !n.disabled);
    if (!els.length) { e.preventDefault(); return; }
    const first = els[0], last = els[els.length - 1];
    if (e.shiftKey && (document.activeElement === first || !node.contains(document.activeElement))) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && (document.activeElement === last || !node.contains(document.activeElement))) { e.preventDefault(); first.focus(); }
  }
  function onWindowKey(e) {
    if (document.activeElement && document.activeElement !== document.body) return;
    if (e.key === "Escape") { e.stopPropagation(); onEscape?.(); }
    else if (e.key === "Tab") { e.preventDefault(); firstFocusable(node).focus(); }
  }
  node.addEventListener("keydown", onkeydown);
  window.addEventListener("keydown", onWindowKey);
  return {
    update(o) { onEscape = o?.onEscape; },
    destroy() {
      node.removeEventListener("keydown", onkeydown);
      window.removeEventListener("keydown", onWindowKey);
      if (prev && prev.focus && document.contains(prev)) prev.focus();
    },
  };
}

// refocus moves focus to the window's main button after a phase change.
export function refocus(node) {
  if (!node) return;
  queueMicrotask(() => { if (!node.contains(document.activeElement)) firstFocusable(node).focus(); });
}
