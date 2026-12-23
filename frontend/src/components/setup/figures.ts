// What the stars draw, like constellations: a spark goes along the lines and leaves a star
// at each corner. Coordinates are around 0,0 in units of the figure's own size.
import { clamp, mix, ramp } from "./motion";

export type Pen = CanvasRenderingContext2D;
type Point = readonly [x: number, y: number];

interface Figure {
  wide: number;
  high: number;
  /** `unit` is how large to draw it, and `time` how long it has been there, in seconds. */
  draw(g: Pen, unit: number, time: number, alpha: number, font: string): void;
}

const WHITE = "#eef0f5";
const WARM = "#ffd2b8";
const MONO = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";

/** Soft light in a colour, drawn once. */
function halo(colour: string) {
  const canvas = Object.assign(document.createElement("canvas"), { width: 64, height: 64 });
  const g = canvas.getContext("2d")!;
  const light = g.createRadialGradient(32, 32, 0, 32, 32, 32);
  for (const [at, alpha] of [[0, "80"], [0.25, "4d"], [0.55, "17"], [1, "00"]] as const)
    light.addColorStop(at, colour + alpha); // prettier-ignore
  g.fillStyle = light;
  g.fillRect(0, 0, 64, 64);
  return canvas;
}
const halos = { [WHITE]: halo(WHITE), [WARM]: halo(WARM) } as Record<string, HTMLCanvasElement>;

/** A star, with a little light around it. */
function dot(g: Pen, x: number, y: number, r: number, alpha: number, colour = WHITE) {
  if (alpha <= 0) return;
  g.globalAlpha = alpha;
  g.drawImage(halos[colour], x - 5 * r, y - 5 * r, 10 * r, 10 * r);
  g.fillStyle = colour;
  g.beginPath();
  g.arc(x, y, r, 0, 6.3);
  g.fill();
}

const thin = (unit: number) => clamp(unit * 0.5, 1, 1.6);

/** Draws a line through points as far as `done`, from 0 to 1, with its stars and the spark. */
export function trace(
  g: Pen,
  unit: number,
  points: Point[],
  done: number,
  alpha: number,
  size = 1,
  lines = true,
) {
  if (done <= 0 || alpha <= 0) return;
  const steps = points.map(([x, y], i) => {
    const [fromX, fromY] = points[Math.max(i - 1, 0)];
    return Math.hypot(x - fromX, y - fromY);
  });
  let left = done * steps.reduce((a, b) => a + b, 0) + 1e-6;
  const reached: { x: number; y: number; since: number }[] = [];
  let [x, y] = points[0];
  g.beginPath();
  for (const [i, to] of points.entries()) {
    if (left < 0) break;
    const part = Math.min(1, left / (steps[i] || 1));
    x = i ? mix(points[i - 1][0], to[0], part) : x;
    y = i ? mix(points[i - 1][1], to[1], part) : y;
    g.lineTo(x * unit, y * unit);
    left -= steps[i];
    if (left >= 0) reached.push({ x, y, since: left });
  }
  if (lines) {
    g.globalAlpha = alpha * 0.5;
    g.strokeStyle = WHITE;
    g.lineWidth = thin(unit);
    g.lineJoin = "round";
    g.stroke();
  }
  for (const [i, star] of reached.entries()) {
    // Each one flares up as the spark passes.
    const flare = done < 1 ? 1 + 0.9 * (1 - clamp(star.since / 14)) : 1;
    const own = [1, 0.75, 1.15, 0.85, 0.95][i % 5];
    dot(g, star.x * unit, star.y * unit, 2.2 * size * own * flare, alpha);
  }
  if (done < 1) dot(g, x * unit, y * unit, 2.8 * size, alpha, WARM);
}

function say(
  g: Pen,
  text: string,
  x: number,
  y: number,
  size: number,
  alpha: number,
  font: string,
) {
  if (alpha <= 0) return;
  g.globalAlpha = alpha;
  g.fillStyle = WHITE;
  g.font = `${size}px ${font}`;
  g.textAlign = "center";
  g.textBaseline = "middle";
  g.fillText(text, x, y);
}

/** Sept's bubble, from the tip of its tail and back to it. */
// prettier-ignore
export const bubble: Point[] = [
  [-22, 33], [-22, 21], [-29, 10], [-29, -10], [-17, -22], [17, -22], [29, -10], [29, 10],
  [17, 22], [-7, 22], [-22, 33],
];

/** The same, as large as what is in it needs. */
// prettier-ignore
const speech = (x: number, y: number, tail: number, side = 1, by = 0): Point[] =>
  ([
    [-x * 0.68, y + tail], [-x * 0.76, y], [-x, y * 0.45], [-x, y * -0.45], [-x * 0.8, -y],
    [x * 0.8, -y], [x, y * -0.45], [x, y * 0.45], [x * 0.8, y], [-x * 0.38, y], [-x * 0.68, y + tail],
  ] as Point[]).map(([px, py]) => [px * side + by, py]);

const tilt = -0.3;
const ring = Array.from({ length: 8 }, (_, i): Point => {
  const angle = (i / 7) * 2 * Math.PI;
  return [-32 + 17 * Math.cos(angle), 17 * Math.sin(angle)];
});
const blade: Point[] = [[16, 0], [16, 11], [16, 0], [30, 0], [30, 15], [30, 0], [44, 0]]; // prettier-ignore
const key = [...ring, ...blade].map(([x, y]): Point => [
  x * Math.cos(tilt) - y * Math.sin(tilt),
  x * Math.sin(tilt) + y * Math.cos(tilt),
]);

const mine = speech(29, 12, 8, 1, -66);
const theirs = speech(29, 12, 8, -1, 66);
const node: Point[] = [[0, -8], [7, 0], [0, 8], [-7, 0], [0, -8]]; // prettier-ignore
/** What is said, and what the node makes of it. The first is ours, and then they answer. */
const said = [
  { text: "Tea at 8?", sealed: "q7Vx…2fKd" },
  { text: "With cake?", sealed: "Zt0m…9bWe" },
];
const TURN = 3.4;
const TURNS = 6;

const once = speech(44, 17, 11);
const twice = speech(53, 26, 13);

/** For the steps after the first. */
export const figures: Figure[] = [
  {
    wide: 118,
    high: 52,
    draw: (g, unit, time, alpha) =>
      trace(g, unit, key, ramp(time, 0, 1.7), alpha, clamp(unit / 2.4, 0.8, 1.3)),
  },
  {
    wide: 196,
    high: 54,
    draw(g, unit, time, alpha, font) {
      const size = clamp(unit / 2.6, 0.75, 1.1);
      trace(g, unit, mine, ramp(time, 0, 0.9), alpha, size);
      trace(g, unit, node, ramp(time, 0.5, 1.1), alpha, size);
      trace(g, unit, theirs, ramp(time, 0.6, 1.5), alpha, size);
      // The way there.
      g.fillStyle = WHITE;
      g.globalAlpha = 0.3 * alpha * ramp(time, 1, 1.5);
      for (let x = 11; x < 35; x += 3.4)
        for (const side of [-1, 1]) g.fillRect(side * x * unit - 0.7, -0.7, 1.4, 1.4);
      const small = clamp(5 * unit, 10, 13);
      say(g, "node", 0, 16 * unit, small, 0.7 * alpha * ramp(time, 0.9, 1.4), font);

      const turn = clamp(Math.floor((time - 1.4) / TURN), 0, TURNS - 1);
      const t = Math.min(time - 1.4 - turn * TURN, TURN);
      const side = turn % 2 ? -1 : 1;
      const { text, sealed } = said[turn % 2];
      const words = clamp(7.6 * unit, 7, 21);
      // The last one stays, on both devices.
      const stays = turn === TURNS - 1 ? 1 : 1 - ramp(t, TURN - 0.35, TURN);
      say(g, text, -66 * side * unit, 0, words, alpha * ramp(t, 0, 0.3) * stays, font);
      say(g, text, 66 * side * unit, 0, words, alpha * ramp(t, 1.75, 2) * stays, font);
      // Without movement, all of it shows at once.
      const passing = ramp(t, 0.95, 1.1) * (time === Infinity ? 1 : 1 - ramp(t, 1.8, 2.2));
      say(g, sealed, 0, -17 * unit, clamp(6 * unit, 9, 15), 0.85 * alpha * passing, MONO);
      const way = mix(-37, 0, ramp(t, 0.35, 1.05)) + mix(0, 37, ramp(t, 1.25, 1.85));
      const spark = ramp(t, 0.3, 0.45) * (1 - ramp(t, 1.8, 1.95));
      dot(g, way * side * unit, 0, 2.6 * size + 0.6, alpha * spark, WARM);
    },
  },
  {
    wide: 112,
    high: 68,
    draw(g, unit, time, alpha) {
      const size = clamp(unit / 2.4, 0.75, 1.2);
      g.save();
      g.translate(0, -6 * unit);
      // Someone talks, and is quiet in the end.
      const loud = 1 - ramp(time, 34, 38);
      const at = Math.min(time, 38);
      for (let i = -6; i <= 6; i++) {
        const out = ramp(time, 0.06 * (i + 6), 0.06 * (i + 6) + 0.4);
        const wave = Math.sin(at * 5.2 + i * 1.1) * Math.sin(at * 2.1 + i * 0.45);
        const tall = 2 + 10 * Math.abs(mix(Math.sin(i * 1.7), wave, loud)) * Math.cos(i / 5);
        const [x, y] = [i * 5.3 * unit, tall * out * unit];
        g.globalAlpha = 0.5 * alpha * out;
        g.strokeStyle = WHITE;
        g.lineWidth = thin(unit);
        g.beginPath();
        g.moveTo(x, -y);
        g.lineTo(x, y);
        g.stroke();
        for (const end of [-y, y]) dot(g, x, end, 1.6 * size, alpha * out);
      }
      trace(g, unit, once, ramp(time, 1, 2.1), alpha, size);
      trace(g, unit, twice, ramp(time, 2.2, 3.4), alpha, size);
      g.restore();
    },
  },
];
