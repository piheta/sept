export const clamp = (v: number, low = 0, high = 1) => Math.min(Math.max(v, low), high);
export const mix = (a: number, b: number, t: number) => a + (b - a) * t;

/** 0 until `from`, 1 after `to`, and smooth in between. */
export function ramp(t: number, from: number, to: number) {
  const p = clamp((t - from) / (to - from));
  return p * p * (3 - 2 * p);
}

/** The same numbers each time, from 0 to 1 (mulberry32). */
export function random(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/**
 * Follows a number like something with weight does, also when that changes on the way.
 * With a `grip` below 1 it goes a little too far first.
 */
export class Spring {
  to: number;
  #speed = 0;

  constructor(
    public x: number,
    readonly pull: number,
    readonly grip = 1,
  ) {
    this.to = x;
  }

  move(seconds: number) {
    // In small steps, or it flies off when a frame takes long.
    const steps = Math.ceil(seconds * 120);
    const dt = seconds / steps;
    for (let i = 0; i < steps; i++) {
      this.#speed +=
        ((this.to - this.x) * this.pull - 2 * this.grip * this.#speed) * this.pull * dt;
      this.x += this.#speed * dt;
    }
  }

  jump() {
    this.x = this.to;
    this.#speed = 0;
  }

  get rests() {
    return Math.abs(this.to - this.x) < 5e-4 && Math.abs(this.#speed) < 5e-4;
  }
}
