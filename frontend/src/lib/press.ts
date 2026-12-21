/** How far the pointer moves before a press becomes a drag. */
export const SLOP = 4;

let dropped = false;

/** Notes that a drag just ended, so that its click doesn't also open what was dragged. */
export function markDropped() {
  dropped = true;
  setTimeout(() => (dropped = false));
}

/** True for the click that ends a drag. */
export const justDropped = () => dropped;
