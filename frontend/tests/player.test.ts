import { afterAll, beforeAll, expect, test } from "bun:test";
import { Player } from "../src/lib/player";

const scope = globalThis as any;
const real = { setTimeout: scope.setTimeout, now: performance.now };
let now = 0;
let waiting: { at: number; run: () => void }[] = [];

beforeAll(() => {
  performance.now = () => now;
  scope.Audio = class {
    play = async () => {};
    setSinkId = async () => {};
  };
  scope.MediaStream = class {};
});
afterAll(() => {
  performance.now = real.now;
  delete scope.Audio;
  delete scope.MediaStream;
});

/** A voice, and a browser around it in which only as much time passes as we say. */
function listen(muted = false) {
  const node = { connect: (to: unknown) => to, disconnect() {}, gain: { setTargetAtTime() {} } };
  const context = {
    createMediaStreamSource: () => node,
    createGain: () => node,
    createAnalyser: () => node,
  };
  const track = Object.assign(new EventTarget(), { muted });
  const receiver = { jitterBufferTarget: 0, track };
  scope.setTimeout = (run: () => void, wait: number) => waiting.push({ at: now + wait, run });
  const player = new Player(receiver as any, context as any, "");
  const begins = () => track.dispatchEvent(new Event("unmute"));
  scope.setTimeout = real.setTimeout;
  let missing = 0;
  /** Lets so many seconds pass, with a gap in each of the first ones. */
  const pass = (seconds: number, gaps = 0, known = true) => {
    for (const end = now + seconds * 1000; now < end;) {
      now += 1000;
      waiting.filter((w) => w.at <= now).forEach((w) => w.run());
      waiting = waiting.filter((w) => w.at > now);
      if (gaps-- > 0) missing += 2000;
      if (known) player.learn(missing, 0);
    }
  };
  return { player, pass, begins, store: () => receiver.jitterBufferTarget };
}

test("what gaps teach us lasts for a minute, and being deafened doesn't count", () => {
  const { player, pass, store } = listen();
  pass(5);
  expect(store()).toBe(0);
  pass(10, 5);
  expect(store()).toBe(160);
  player.silent = true;
  pass(600);
  player.silent = false;
  pass(40);
  expect(store()).toBe(160);
  pass(30);
  expect(store()).toBe(0);
});

test("being deafened isn't a gap, and whoever came meanwhile needs no head start", () => {
  const { player, pass, begins, store } = listen(true);
  player.silent = true;
  pass(60, 60);
  expect(store()).toBe(0);
  player.silent = false;
  begins();
  pass(1, 1);
  expect(store()).toBe(0);
  pass(2, 2);
  expect(store()).toBe(60);
});

test("whoever came while we were deafened teaches us as much as anyone", () => {
  const { player, pass, begins, store } = listen(true);
  player.silent = true;
  pass(60, 0, false); // the browser can't tell anything about them yet
  player.silent = false;
  begins();
  pass(10, 5);
  expect(store()).toBe(160);
});
