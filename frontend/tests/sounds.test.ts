import { expect, spyOn, test } from "bun:test";
import { play, stayAwake } from "../src/lib/sounds";

let asleep = false;
const node = (): object => ({
  frequency: {},
  gain: {
    setValueAtTime() {},
    linearRampToValueAtTime() {},
    exponentialRampToValueAtTime() {},
  },
  connect: node,
  start() {},
  stop() {},
});
(globalThis as any).AudioContext = class {
  currentTime = 0;
  createOscillator = node;
  createGain = node;
  resume = async () => void (asleep = false);
  suspend = async () => void (asleep = true);
};

test("sounds let go of the speakers after the last one, but not during a call", () => {
  const wait = spyOn(globalThis, "setTimeout").mockImplementation(((done: () => void) => {
    waiting = done;
    return 1;
  }) as any);
  const clear = spyOn(globalThis, "clearTimeout").mockImplementation(() => (waiting = () => {}));
  let waiting = () => {};
  const later = () => (waiting(), asleep);
  play("message");
  expect(later()).toBe(true);
  stayAwake(true);
  play("join");
  expect(later()).toBe(false);
  play("mute");
  expect(later()).toBe(false);
  stayAwake(false); // also if nothing is played as the call ends
  expect(later()).toBe(true);
  play("hangup");
  expect(later()).toBe(true);
  play("message");
  stayAwake(true);
  expect(later()).toBe(false);
  wait.mockRestore();
  clear.mockRestore();
});
