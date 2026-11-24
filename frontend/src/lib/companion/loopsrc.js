// Which media id the companion <img> shows:
//   1. the loop of the state the variant belongs to (its poster when motion
//      is not allowed)
//   2. else the variant's own `motion`, when motion is allowed
//   3. else the variant's still `file`.
// The state loop comes first since 2026-11-23 (owner): spec 2026-11-21 §5.2
// put the variant's motion first, and a re-imported pack whose stills still
// carried an old `motion` played it over every loop the owner made, with
// nothing in Settings to say why.
// `slot` is the slot the SHOWN variant came from, not the slot being held: the
// variant only changes when a fade commits, so the loop changes with it.
export function artSrc({ variant, slot, loops, motionAllowed }) {
  if (!variant?.id) return "";
  const loop = loops?.slots?.[slot];
  if (loop?.motionId && loop?.posterId) {
    return "/media/pack/" + (motionAllowed ? loop.motionId : loop.posterId);
  }
  if (variant.motionId) {
    return "/media/pack/" + (motionAllowed ? variant.motionId : variant.id);
  }
  return "/media/pack/" + variant.id;
}
