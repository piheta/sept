// The picture behind the first setup, on one canvas. Stars draw a speech bubble, dusk
// falls in it as on Sept's icon, and the view goes in. In that land, stars draw what each
// step is about. For the name it all gathers in the bubble again, and stays there for the
// words. Then that becomes the person's own picture in the app.
import type { AvatarArt } from "../../lib/avatar";
import { bubble, figures, trace, type Pen } from "./figures";
import { clamp, mix, random, ramp, Spring } from "./motion";

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

type Rgb = readonly [number, number, number];

/** The step for who they are. Above that, the bubble holds their picture. */
export const NAME = 5;

/** When things happen, in seconds. */
const CLOSED = 1.5; // the stars have drawn the bubble
const INSIDE = 2.75; // the view goes in
const RISEN = 3.7; // the name comes up behind the hills
const READY = 4.4; // the text appears
/** After so long on one step, nothing moves any more. */
const REST = 40;

// The bubble in the units of build/appicon.svg, around the middle of its body.
const WIDE = 29;
const HIGH = 22;
const TAIL = 11;

/** The sky from the top to the horizon, at dusk and at night. */
const SKY: [at: number, dusk: Rgb, night: Rgb][] = [
  [0, [13, 19, 35], [6, 10, 20]],
  [0.35, [22, 30, 54], [11, 18, 36]],
  [0.65, [42, 43, 75], [19, 28, 54]],
  [0.85, [78, 62, 90], [33, 41, 72]],
  [1, [132, 95, 103], [46, 52, 84]],
];

interface Hill {
  dusk: Rgb;
  night: Rgb;
  /** How far above the last ridge, as a part of the height that one has. */
  up: number;
  /** How far it goes by from one step to the next. */
  near: number;
  waves: [size: number, length: number, start: number][];
}
/** The ridges from the back to the front. The last one carries the text. */
// prettier-ignore
const HILLS: Hill[] = [
  { dusk: [70, 73, 107], night: [32, 38, 66], up: 0.36, near: 0.3, waves: [[0.05, 3.1, 5.6], [0.018, 7.3, 1]] },
  { dusk: [45, 49, 80], night: [22, 27, 50], up: 0.25, near: 0.55, waves: [[0.038, 3.7, 3.2], [0.014, 8.9, 0]] },
  { dusk: [28, 34, 58], night: [16, 21, 40], up: 0.13, near: 0.9, waves: [[0.034, 3.4, 0.6], [0.012, 7.9, 4]] },
  { dusk: [17, 24, 43], night: [12, 17, 32], up: 0, near: 1.4, waves: [[0.022, 2.6, 2.4], [0.009, 6.1, 1]] },
];
const GLOW = "255, 190, 160";

const rgb = (c: Rgb) => `rgb(${c.map(Math.round).join()})`;
const blend = (a: Rgb, b: Rgb, t: number): Rgb => [
  mix(a[0], b[0], t),
  mix(a[1], b[1], t),
  mix(a[2], b[2], t),
];

const dice = random(7);
const STARS = Array.from({ length: 190 }, () => ({
  x: dice(),
  y: dice() ** 1.4, // fewer near the horizon
  size: 0.45 + 1.05 * dice() ** 4,
  light: 0.35 + 0.65 * dice(),
  phase: dice() * 6.3,
}));

/**
 * Sept's bubble around 0,0. `round` goes from the straight lines between its stars (0) to
 * the icon (1), and `square` from the bubble to the shape of a picture in the app.
 */
function outline(round: number, square: number) {
  const bottom = mix(HIGH, WIDE, square);
  const r = mix(12, 0.26 * 2 * WIDE, square);
  const path = new Path2D();
  const corner = (cx: number, cy: number, ax: number, ay: number, bx: number, by: number) => {
    const [mx, my] = [(ax + bx) / 2, (ay + by) / 2];
    path.lineTo(ax, ay);
    path.quadraticCurveTo(mix(mx, cx, round), mix(my, cy, round), bx, by);
  };
  const foot = mix(-22, r - WIDE, square);
  path.moveTo(r - WIDE, -bottom);
  corner(WIDE, -bottom, WIDE - r, -bottom, WIDE, r - bottom);
  corner(WIDE, bottom, WIDE, bottom - r, WIDE - r, bottom);
  path.lineTo(mix(-7, foot, square), bottom);
  path.lineTo(foot, bottom + TAIL * (1 - square));
  const heel = bottom - 1 + square;
  corner(-WIDE, mix(bottom - 4, bottom, square), foot, heel, -WIDE, bottom - r);
  corner(-WIDE, -bottom, -WIDE, r - bottom, r - WIDE, -bottom);
  path.closePath();
  return path;
}

export class Scene {
  /** What the bubble holds from their name on, in place of the hills. */
  picture: CanvasImageSource | AvatarArt | null = null;

  #canvas: HTMLCanvasElement;
  #pen: Pen;
  #calm: boolean;
  #level: () => number;
  #font: string;
  #size: ResizeObserver;

  #step = 0;
  /** Where the text begins, as a part of the window's height. */
  #ground = 0.6;
  /** Where the bubble goes when it is not all around us. Null is the middle. */
  #box: Box | null = null;
  #landing = false;

  /** Seconds since the start, and since this step began. */
  #time = 0;
  #since = 0;
  #frame = 0;
  #last = 0;
  #rate = 1;
  #ready: (() => void) | undefined;

  #inside = new Spring(0, 3.3);
  #round = new Spring(0, 9, 0.45);
  #rise = HILLS.map(() => new Spring(0, 5.5, 0.75));
  #word = new Spring(0, 3.2, 0.85);
  #pan = new Spring(0, 4);
  #front = new Spring(0.9, 4);
  #night = new Spring(0, 3);
  #shown = new Spring(0, 7);
  #square = new Spring(0, 9);
  #place = [new Spring(0.5, 7), new Spring(0.45, 7), new Spring(0.3, 7)];
  #loud = new Spring(0, 13);
  /** How loud it was, the latest first. It rolls out over the hills from the middle. */
  #voice = new Float32Array(72);
  #heard = 0;

  /** `level` tells how loud the microphone is, from 0 to 1. `calm` leaves out all movement. */
  constructor(canvas: HTMLCanvasElement, calm: boolean, level: () => number, ready: () => void) {
    this.#canvas = canvas;
    this.#pen = canvas.getContext("2d")!;
    this.#calm = calm;
    this.#level = level;
    this.#ready = ready;
    this.#font = getComputedStyle(canvas).fontFamily;
    this.#size = new ResizeObserver(() => this.#resize());
    this.#size.observe(canvas);
    document.addEventListener("visibilitychange", this.#wake);
    if (calm) this.#time = 1000;
  }

  /** Goes to a step whose text begins at `ground`, from 0 at the top to 1. */
  show(step: number, ground: number) {
    if (step !== this.#step) this.#since = 0;
    this.#step = step;
    this.#ground = ground;
    this.#wake();
  }

  /** Puts the bubble in this place, once it's small. */
  hold(box: Box) {
    this.#box = box;
    this.#wake();
  }

  /** An attachment for an element in a form, which keeps the bubble there. */
  holder = (node: HTMLElement) => {
    const place = () => this.hold(node.getBoundingClientRect());
    const size = new ResizeObserver(place);
    size.observe(node);
    size.observe(node.closest("form")!); // it moves when an error appears
    addEventListener("resize", place);
    return () => {
      size.disconnect();
      removeEventListener("resize", place);
    };
  };

  /** Plays the beginning at once. */
  hurry() {
    if (this.#time < READY) this.#rate = 9;
  }

  /** The bubble becomes a picture in the app. */
  land(box: Box) {
    this.#landing = true;
    this.hold(box);
  }

  stop() {
    cancelAnimationFrame(this.#frame);
    this.#size.disconnect();
    document.removeEventListener("visibilitychange", this.#wake);
    this.#frame = -1;
  }

  paint(picture: ImageBitmap | null) {
    this.picture = picture;
    this.#wake();
  }

  #resize() {
    const { clientWidth: w, clientHeight: h } = this.#canvas;
    // Soft shapes don't need every pixel of a large screen, and drawing those takes long.
    const ratio = Math.min(devicePixelRatio, 2, Math.sqrt(4e6 / (w * h || 1)));
    this.#canvas.width = Math.round(w * ratio);
    this.#canvas.height = Math.round(h * ratio);
    this.#wake();
    this.#draw(); // or it flickers while someone resizes the window
  }

  #wake = () => {
    if (this.#frame || document.hidden) return;
    this.#last = 0;
    this.#frame = requestAnimationFrame(this.#next);
  };

  #next = (now: number) => {
    this.#frame = 0;
    const passed = this.#last ? Math.min((now - this.#last) / 1000, 0.05) : 1 / 60;
    this.#last = now;
    const rests = this.#move(passed * this.#rate);
    this.#draw();
    if (this.#time >= READY) {
      this.#rate = 1;
      this.#ready?.();
      this.#ready = undefined;
    }
    if (!document.hidden && !rests) this.#frame = requestAnimationFrame(this.#next);
  };

  /** Moves everything on, and tells whether nothing moves any more. */
  #move(seconds: number) {
    const { clientWidth: w, clientHeight: h } = this.#canvas;
    if (!w || !h) return true; // until there is a window again
    const step = this.#step;
    this.#time += seconds;
    this.#since += seconds;
    const t = this.#time;

    this.#inside.to = step !== NAME && t > INSIDE ? 1 : 0;
    this.#round.to = t > CLOSED ? 1 : 0;
    this.#rise.forEach((s, i) => (s.to = t > CLOSED + 0.1 + 0.13 * i ? 1 : 0));
    this.#word.to = step === 0 && t > RISEN ? 1 : 0;
    this.#pan.to = step;
    this.#front.to = step !== NAME && t > INSIDE ? this.#ground : 0.9;
    this.#night.to = [0, 0.5, 0.8, 1, 0.75, 0][step];
    this.#shown.to = this.picture ? 1 : 0;
    this.#square.to = this.#landing ? 1 : 0;
    // In the middle, a bubble as high as two fifths of the window.
    const box = this.#box;
    const size = box ? box.height / h : 0.4;
    this.#place[0].to = box ? (box.x + box.width / 2) / w : 0.5;
    this.#place[1].to = box ? (box.y + box.height / 2) / h : 0.5;
    this.#place[2].to = size;

    const springs = [
      ...this.#rise, ...this.#place, this.#inside, this.#round, this.#word, this.#pan,
      this.#front, this.#night, this.#shown, this.#square,
    ]; // prettier-ignore
    if (this.#calm) {
      for (const s of springs) s.jump();
      return true;
    }
    if (step === NAME && this.#since === seconds) for (const s of this.#place) s.jump();
    for (const s of springs) s.move(seconds);

    this.#loud.to = this.#level();
    this.#heard += seconds * 60;
    for (; this.#heard >= 1; this.#heard--) {
      this.#loud.move(1 / 60);
      this.#voice.copyWithin(1, 0);
      this.#voice[0] = this.#loud.x;
    }
    const quiet = this.#voice.every((v) => v < 0.005);
    return t > READY && this.#since > REST && quiet && springs.every((s) => s.rests);
  }

  #draw() {
    const g = this.#pen;
    const { clientWidth: w, clientHeight: h } = this.#canvas;
    if (!w || !h) return;
    const ratio = this.#canvas.width / w;
    g.setTransform(ratio, 0, 0, ratio, 0, 0);
    g.clearRect(0, 0, w, h);

    const inside = clamp(this.#inside.x);
    const [px, py, size] = this.#place.map((s) => s.x);
    const square = clamp(this.#square.x);
    // With its tail the bubble is 55 units high, and a picture 58.
    const small = (size * h) / mix(2 * HIGH + TAIL, 2 * WIDE, square);
    const large = 1.25 * Math.max(w / (2 * WIDE), h / (2 * HIGH));
    const unit = small * (large / small) ** inside * mix(0.93, 1, this.#round.x);
    const x = mix(px * w, w / 2, inside);
    const y = mix(py * h - (TAIL / 2) * (1 - square) * small, h / 2, inside);
    const lit = ramp(this.#time, CLOSED, CLOSED + 0.7);

    if (this.#time < INSIDE + 2 && this.#step < NAME) this.#drawAround(w, h, 1 - inside);
    if (lit > 0) {
      g.save();
      const shape = outline(this.#round.x, square);
      g.translate(x, y);
      g.scale(unit, unit);
      if (inside < 0.995) g.clip(shape);
      g.globalAlpha = lit;
      const shown = clamp(this.#shown.x);
      if (shown < 1 || !this.picture) {
        // The land is as large as the window, and all of it fits into the small bubble.
        const k = mix(2 * HIGH + TAIL, h / unit, ramp(inside, 0, 1)) / h;
        g.save();
        g.translate(0, (TAIL / 2) * (1 - inside));
        g.scale(k, k);
        g.translate(-w / 2, -h / 2);
        const half = Math.min(WIDE / k, w / 2 / (k * unit) + Math.abs(x - w / 2) / (k * unit)) + 2;
        this.#drawLand(w, h, w / 2 - half, w / 2 + half, inside, k * unit);
        g.restore();
      }
      if (shown > 0 && this.picture) {
        g.globalAlpha = shown;
        this.#drawPicture(square);
      }
      g.restore();
      if (inside < 0.6) {
        // The lines between the stars bend outwards, and become the edge.
        const fresh = 1 - ramp(this.#time, CLOSED, CLOSED + 0.6);
        g.save();
        g.translate(x, y);
        g.scale(unit, unit);
        g.globalAlpha = (1 - inside / 0.6) * (1 - square) * mix(0.2, 0.5, fresh);
        g.strokeStyle = "#fff";
        g.lineWidth = mix(0.7, 1.5 / unit, fresh);
        g.stroke(shape);
        g.restore();
      }
    }
    if (this.#time < INSIDE && this.#step < NAME) {
      g.save();
      g.translate(x, y);
      const left = 1 - ramp(this.#time, CLOSED + 0.2, CLOSED + 0.9);
      trace(g, unit, bubble, ramp(this.#time, 0.25, CLOSED), left, 1, lit === 0);
      g.restore();
    }
  }

  /** A few stars around the bubble, before the view goes in. */
  #drawAround(w: number, h: number, alpha: number) {
    const g = this.#pen;
    g.fillStyle = "#fff";
    for (const [i, s] of STARS.slice(0, 60).entries()) {
      g.globalAlpha = 0.6 * s.light * alpha ** 2 * ramp(this.#time, 0.01 * i, 0.01 * i + 0.8);
      g.beginPath();
      g.arc(s.x * w, s.y * h * 1.2, s.size, 0, 6.3);
      g.fill();
    }
    g.globalAlpha = 1;
  }

  /** The land from `left` to `right`, in pixels of the window. `k` is how large those are now. */
  #drawLand(w: number, h: number, left: number, right: number, inside: number, k: number) {
    const g = this.#pen;
    const front = this.#front.x * h;
    const pan = this.#pan.x;
    const night = this.#night.x;
    const horizon = front * (1 - HILLS[0].up);
    const lit = g.globalAlpha;

    const sky = g.createLinearGradient(0, 0, 0, horizon);
    for (const [at, dusk, dark] of SKY) sky.addColorStop(at, rgb(blend(dusk, dark, night)));
    g.fillStyle = sky;
    g.fillRect(left, -2, right - left, h + 4);

    this.#drawStars(w, horizon, k, night, lit * clamp(this.#rise[0].x));

    // Seen from within, the large star of the icon is the moon. It stays out of the way.
    const x = mix(w / 2 + 0.218 * h, 0.89 * w, inside);
    const y = mix(0.2 * h, Math.max(0.2 * front, 26), inside);
    const r = mix(0.036 * h, clamp(0.03 * front, 6, 12), inside);
    const halo = g.createRadialGradient(x, y, r, x, y, 7 * r);
    halo.addColorStop(0, "rgba(205, 215, 245, 0.2)");
    halo.addColorStop(0.3, "rgba(205, 215, 245, 0.07)");
    halo.addColorStop(1, "rgba(205, 215, 245, 0)");
    g.globalAlpha = lit * mix(1, mix(ramp(w, 480, 640), ramp(w, 760, 900), clamp(pan)), inside);
    for (const [size, fill] of [[7 * r, halo], [r, "#eef0f5"]] as const) {
      g.fillStyle = fill;
      g.beginPath();
      g.arc(x, y, size, 0, 6.3);
      g.fill();
    } // prettier-ignore
    g.globalAlpha = lit;

    // The last light, low over the hills.
    const reach = Math.max(0.55 * h, 0.4 * w * inside);
    const glow = g.createRadialGradient(0, 0, 0, 0, 0, reach);
    const strong = mix(0.72, 0.16, night) * clamp(this.#rise[0].x);
    glow.addColorStop(0, `rgba(${GLOW}, ${strong})`);
    glow.addColorStop(0.45, `rgba(232, 144, 126, ${strong * 0.36})`);
    glow.addColorStop(1, "rgba(232, 144, 126, 0)");
    g.save();
    g.translate(w / 2 + 0.09 * h - 0.06 * w * pan, horizon + 0.02 * h);
    g.scale(1, 0.46);
    g.fillStyle = glow;
    g.fillRect(-reach, -reach, 2 * reach, 2 * reach);
    g.restore();

    for (const [i, hill] of HILLS.entries()) {
      if (i === 2 && this.#word.x > 0.001) this.#drawWord(w, front);
      if (i === 3) this.#drawFigures(w, horizon, inside);
      const colour = blend(hill.dusk, hill.night, night);
      const top = front * (1 - hill.up);
      // Haze gathers below each ridge, and thins towards us.
      const shade = g.createLinearGradient(0, top - 0.06 * front, 0, top + 0.26 * front);
      const haze = blend(SKY[4][1], SKY[4][2], night);
      shade.addColorStop(0, rgb(colour));
      shade.addColorStop(1, rgb(i === 3 ? blend(colour, [9, 13, 24], 0.8) : blend(colour, haze, 0.2 - 0.05 * i))); // prettier-ignore
      g.fillStyle = shade;
      g.beginPath();
      g.moveTo(left, h + 2);
      const stride = (right - left) / 130;
      for (let x = left; x < right + stride; x += stride) g.lineTo(x, this.#ridge(i, x, w, h));
      g.lineTo(right + stride, h + 2);
      g.fill();
    }
  }

  /** How high a ridge is at `x`. */
  #ridge(i: number, x: number, w: number, h: number) {
    const { up, near, waves } = HILLS[i];
    const front = this.#front.x * h;
    const at = (x - w / 2) / h + this.#pan.x * near;
    let y = front * (1 - up) + (1 - this.#rise[i].x) * 0.5 * h;
    for (const [size, length, start] of waves) y -= front * size * Math.sin(at * length + start);
    // What the microphone hears rolls out from the middle, a little later on each ridge.
    const far = Math.hypot((x - w / 2) / Math.max(w / 2, 240), 0.08) * 52 + (3 - i) * 5;
    const [a, b] = [this.#voice[Math.floor(far)] ?? 0, this.#voice[Math.floor(far) + 1] ?? 0];
    return y - mix(a, b, far % 1) * Math.min(0.2 * h, 0.55 * front) * (1 - far / 90);
  }

  #drawStars(w: number, horizon: number, k: number, night: number, alpha: number) {
    const g = this.#pen;
    g.fillStyle = "#fff";
    const calm = 1 - ramp(this.#since, REST - 6, REST);
    for (const s of STARS) {
      const x = (((s.x - this.#pan.x * 0.05 * s.size) % 1) + 1) % 1;
      const y = s.y;
      // Those near the last light come out later.
      const out = clamp((1.25 - y) * mix(0.75, 1.5, night) - 0.15);
      const blink = 1 - 0.4 * calm * (0.5 + 0.5 * Math.sin(this.#time * 1.4 + s.phase));
      g.globalAlpha = alpha * out * s.light * blink;
      g.beginPath();
      g.arc(x * w, y * horizon, s.size / k ** 0.6, 0, 6.3);
      g.fill();
    }
    g.globalAlpha = 1;
  }

  /** Sept's name, which comes up behind the nearer hills like a moon. */
  #drawWord(w: number, front: number) {
    const g = this.#pen;
    const up = this.#word.x;
    const size = Math.min(0.6 * front, 0.27 * w);
    const base = front * (1 - 0.15) - 0.09 * size;
    g.save();
    g.font = `700 ${size}px ${this.#font}`;
    const letters = [..."Sept"].map((letter) => ({ letter, wide: g.measureText(letter).width }));
    const tight = 0.03 * size;
    const total = letters.reduce((sum, l) => sum + l.wide - tight, tight);
    const light = g.createLinearGradient(0, -0.74 * size, 0, 0);
    light.addColorStop(0, "#f6f3f4");
    light.addColorStop(1, "#ffd9c6");
    g.fillStyle = light;
    g.translate((w - total) / 2 - this.#pan.x * 0.5 * w, base + (1 - up) * 1.1 * size);
    let x = 0;
    for (const { letter, wide } of letters) {
      g.fillText(letter, x, 0);
      x += wide - tight;
    }
    g.restore();
  }

  /** What the stars draw in this step, and what is still on its way out. */
  #drawFigures(w: number, horizon: number, inside: number) {
    const g = this.#pen;
    for (const [i, { wide, high, draw }] of figures.entries()) {
      const away = i + 1 - this.#pan.x;
      if (Math.abs(away) > 0.6) continue;
      const unit = Math.min(
        Math.min(w - 40, Math.max(620, 0.52 * w)) / wide,
        Math.max(0.7 * horizon, 40) / high,
      );
      const time = this.#calm ? Infinity : i + 1 === this.#step ? this.#since - 0.55 : 99;
      g.save();
      g.translate(w / 2 + away * 0.8 * w, Math.max(0.5 * horizon, 34));
      draw(g, unit, time, (1 - Math.abs(away) / 0.6) * inside ** 4, this.#font);
      g.restore();
    }
  }

  /** A picture that they chose, or the one drawn from their key, as large as the bubble. */
  #drawPicture(square: number) {
    const g = this.#pen;
    const picture = this.picture!;
    const bottom = mix(HIGH + TAIL, WIDE, square);
    const top = -mix(HIGH, WIDE, square);
    const size = Math.max(2 * WIDE, bottom - top);
    g.save();
    g.translate(-size / 2, (top + bottom - size) / 2);
    if ("sky" in picture) {
      g.scale(size / 40, size / 40);
      g.fillStyle = picture.sky;
      g.fillRect(-1, -1, 42, 42);
      g.fillStyle = picture.disc.fill;
      g.beginPath();
      g.arc(picture.disc.x, picture.disc.y, picture.disc.r, 0, 6.3);
      g.fill();
      for (const hill of picture.hills) {
        g.fillStyle = hill.fill;
        g.fill(new Path2D(hill.d));
      }
    } else g.drawImage(picture, 0, 0, size, size);
    g.restore();
  }
}
