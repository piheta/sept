/** Small deterministic generator (FNV-1a seed, mulberry32 stream). */
function random(seed: string): () => number {
  let h = 0x811c9dc5;
  for (let i = 0; i < seed.length; i++) h = Math.imul(h ^ seed.charCodeAt(i), 0x01000193);
  return () => {
    h = (h + 0x6d2b79f5) | 0;
    let t = Math.imul(h ^ (h >>> 15), 1 | h);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export interface AvatarArt {
  sky: string;
  disc: { x: number; y: number; r: number; fill: string };
  hills: { d: string; fill: string }[];
}

/** A tiny landscape per key: sky, a disc and two ridges, in related hues. */
export function avatarArt(key: string): AvatarArt {
  const r = random(key);
  const hue = Math.floor(r() * 360);
  const shift = (r() < 0.5 ? -1 : 1) * (25 + r() * 45);
  const tone = (h: number, s: number, l: number) =>
    `hsl(${Math.round((h + 720) % 360)} ${s}% ${l}%)`;
  const ridge = (top: number) => {
    const a = (top + (r() - 0.5) * 14).toFixed(1);
    const b = (top + (r() - 0.5) * 14).toFixed(1);
    const bend = `${(8 + r() * 10).toFixed(1)} ${(top - 4 - r() * 10).toFixed(1)}`;
    return `M0 ${a} Q${bend} 20 ${top.toFixed(1)} T40 ${b} V40 H0Z`;
  };
  return {
    sky: tone(hue + shift, 58, 52),
    disc: {
      x: 9 + r() * 22,
      y: 8 + r() * 9,
      r: 4 + r() * 4.5,
      fill: tone(hue + shift * 2.2, 85, 80),
    },
    hills: [
      { d: ridge(22 + r() * 4), fill: tone(hue + shift * 0.4, 46, 38) },
      { d: ridge(30 + r() * 3), fill: tone(hue, 48, 20) },
    ],
  };
}
