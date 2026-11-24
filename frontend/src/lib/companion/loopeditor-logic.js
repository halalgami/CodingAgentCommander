// Rune-free decisions for the loop editor, unit-tested in node.

const MIN_S = 1.5;
const MAX_S = 5;

/** Keep [in, out) between 1.5 s and 5 s of OUTPUT time ((out-in)/fps/speed),
 *  with in >= 1 and out <= frames-1 (the finder needs a frame on each side).
 *  A window pushed past the end slides back, keeping its length. */
export function clampWindow(inF, outF, fps, speed, frames) {
  const minF = Math.ceil(MIN_S * fps * speed);
  const maxF = Math.floor(MAX_S * fps * speed);
  let i = Math.max(1, Math.round(inF));
  const len = Math.min(maxF, Math.max(minF, Math.round(outF) - i));
  let o = i + len;
  const last = frames - 1;
  if (o > last) {
    o = last;
    i = Math.max(1, o - len);
  }
  return { in: i, out: o };
}

export function debounce(fn, ms) {
  let t = null;
  const d = (...args) => {
    clearTimeout(t);
    t = setTimeout(() => { t = null; fn(...args); }, ms);
  };
  d.cancel = () => { clearTimeout(t); t = null; };
  return d;
}

export const RATING_LABEL = { good: "Good", ok: "OK", visible: "Visible" };

export function outputInfo(p) {
  if (!p) return "";
  const mb = (p.bytes / (1024 * 1024)).toFixed(1);
  return `${p.frames} frames · ${Math.round(p.fps)} fps · ${p.w}×${p.h} · ${mb} MB`;
}

export function candidateLabel(c, index) {
  return `#${index + 1} ${c.inS.toFixed(2)}–${c.outS.toFixed(2)} s · ${RATING_LABEL[c.rating] ?? c.rating}`;
}
