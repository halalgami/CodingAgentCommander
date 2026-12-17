// Pure formatting for Ollama on this Mac (Phase D): sizes, time left, the
// network-exposure warning, fit text and the runtime's status line.
// Node-testable: imports nothing.

// fmtGB: decimal units (10^9), one decimal place; MB below a gigabyte.
export function fmtGB(bytes) {
  const n = Number(bytes) || 0;
  if (n >= 1e9) return (n / 1e9).toFixed(1) + " GB";
  if (n <= 0) return "0 MB";
  return (n / 1e6).toFixed(1) + " MB";
}

// fmtETA takes a Go time.Duration (nanoseconds).
export function fmtETA(ns) {
  const s = Math.round((Number(ns) || 0) / 1e9);
  if (s <= 0) return "";
  if (s < 60) return `${s} s left`;
  if (s < 3600) return `about ${Math.ceil(s / 60)} min left`;
  return `about ${Math.round(s / 3600)} h left`;
}

export function exposedText(addrs) {
  const a = Array.isArray(addrs) ? addrs.filter(Boolean) : [];
  if (!a.length) return "";
  const list = a.length === 1 ? a[0] : a.slice(0, -1).join(", ") + " and " + a[a.length - 1];
  return `Your Ollama also answers on ${list} (your network). Commander only uses 127.0.0.1, but other devices on the network can reach it. Set OLLAMA_HOST=127.0.0.1 to close it.`;
}

export function fitText(f) {
  if (!f) return "";
  if (f.platform === "intel") return "Needs an Apple Silicon Mac.";
  if (!f.known) return "Fit unknown: Commander couldn't read this model's size details. It may not fit; installing is allowed.";
  if (f.fits) return `Fits: needs ${fmtGB(f.need)} of about ${fmtGB(f.budget)} this Mac allows for models.`;
  return `Too big for this Mac: needs ${fmtGB(f.need)}; about ${fmtGB(f.budget)} is available for models.`;
}

// localStatus is the provider row's status line and the one action it offers
// ("start", "install" or "").
export function localStatus(st) {
  const s = st || {};
  if (s.platform === "intel") return { text: "needs an Apple Silicon Mac", ok: false, action: "" };
  if (s.found && s.tooOld) {
    return { text: `Ollama ${s.version} is too old (needs ${s.minVersion} or later); update it`, ok: false, action: "" };
  }
  if (s.found) {
    const where = String(s.base || "").replace(/^https?:\/\//, "");
    return s.managed
      ? { text: `● managed by Commander, v${s.version}`, ok: true, action: "" }
      : { text: `● running (yours, ${where})`, ok: true, action: "" };
  }
  if (s.nonLoopbackHost) return { text: `listening only on ${s.nonLoopbackHost}`, ok: false, action: "" };
  if (s.userInstalled) return { text: "installed, not running", ok: false, action: "start" };
  if (s.installed) return { text: "installed by Commander, not running", ok: false, action: "start-managed" };
  if (s.canInstall) return { text: "not installed", ok: false, action: "install" };
  return { text: "not installed: install Ollama from ollama.com", ok: false, action: "" };
}

// checkStepText names a running check's step (Go's local-model:check-step).
// The first model step also loads the model into memory, which is most of
// the wait on a slow Mac.
export function checkStepText(st) {
  if (!st) return "Checking what it can do…";
  const of = st.of > 1 ? ` (${st.n} of ${st.of})` : "";
  switch (st.step) {
    case "proxy": return "Getting ready to test…";
    case "tools": return `Loading the model and checking tool calls${of}…`;
    case "vision": return st.n === 1 ? `Loading the model and reading the test image${of}…` : `Reading the test image${of}…`;
    default: return "Checking what it can do…";
  }
}

// SESSION_MIN is the context sessions need (Go: localollama.SessionMinContext).
export const SESSION_MIN = 65536;
const n = (v) => Number(v).toLocaleString("en-US");

// failLines turns a check's fail text (Go joins reasons with "; ") into plain
// sentences, each saying what the model can't do and why.
export function failLines(fail) {
  const f = String(fail || "");
  const out = [];
  let m;
  if ((m = f.match(/trained for (\d+) tokens/))) out.push(`It can't run sessions: it was trained for ${n(m[1])} tokens, and sessions need ${n(SESSION_MIN)}.`);
  else if ((m = f.match(/installed with (\d+) tokens of context/))) out.push(`It can't run sessions: it's set up with room for ${n(m[1])} tokens, and sessions need ${n(SESSION_MIN)}.`);
  else if (/no tool support/.test(f)) out.push("It can't run sessions: it doesn't support tools.");
  else if (/no tool calls/.test(f)) out.push("It can't run sessions: it didn't use a tool when asked to.");
  if (/didn't read the test image/.test(f)) out.push("It can't describe images: it didn't read the test image.");
  if (!out.length && f) out.push(f.charAt(0).toUpperCase() + f.slice(1) + ".");
  return out;
}

// contextLabel is one context choice in the add window: size, memory, and
// what the model could be used for at that size.
export function contextLabel(ch, vision) {
  const use = ch.tokens >= SESSION_MIN ? "sessions" : vision ? "image helper only" : "too small to use";
  return `${n(ch.tokens)} tokens · ${fmtGB(ch.need)} · ${use}${ch.fits ? "" : " · too big for this Mac"}`;
}
