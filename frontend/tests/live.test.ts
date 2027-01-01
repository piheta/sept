import { expect, test } from "bun:test";
import { LiveScreens } from "../src/lib/live";
import type { Participant } from "../src/lib/types";

/** `connection` is what changes when their connection does. */
const person = (key: string, connection: string, ...screens: string[]): Participant => ({
  session: `${key}-session`,
  key,
  device: key,
  muted: false,
  deafened: false,
  view: "",
  most: "",
  shares: [
    { id: `${key}-${connection}`, kind: "mic" },
    ...screens.map((id) => ({ id, kind: "screen" as const })),
  ],
});

const camera = { id: "camera", kind: "camera" as const };

/** Plays one state after another, a second apart, and gives those that count as going live. */
function live(...states: [others: Participant[], connected?: boolean, seconds?: number][]) {
  const screens = new LiveScreens();
  let now = 1_000_000;
  return states.flatMap(([others, connected = true, seconds = 1], i) => {
    now += seconds * 1000;
    return screens.started("server/lounge", others, connected, now) ? [i] : [];
  });
}

test("someone who starts to share goes live, once per screen", () => {
  const ann = person("ann", "1");
  const one = person("ann", "1", "a");
  const two = person("ann", "1", "a", "b");
  expect(live([[ann]], [[one]], [[one]], [[two]], [[one]])).toEqual([1, 3]);
});

test("someone who stops and starts again goes live again, also with the same id", () => {
  const ann = person("ann", "1");
  const sharing = person("ann", "1", "a");
  expect(live([[ann]], [[sharing]], [[ann]], [[sharing]])).toEqual([1, 3]);
});

test("screens that were there when we came aren't new", () => {
  const sharing = person("ann", "1", "a");
  expect(live([[sharing]], [[sharing]])).toEqual([]);
  expect(live([[sharing], false], [[sharing]], [[sharing, person("bo", "1", "b")]])).toEqual([2]);
});

test("another call starts over", () => {
  const screens = new LiveScreens();
  expect(screens.started("server/one", [], true)).toBe(false);
  expect(screens.started("server/two", [person("ann", "1", "a")], true)).toBe(false);
});

test("cameras and people without a screen don't count", () => {
  const ann = person("ann", "1");
  const filming = { ...ann, shares: [...ann.shares, camera] };
  expect(live([[]], [[ann]], [[filming]])).toEqual([]);
});

test("someone whose connection recovers isn't new", () => {
  const before = person("ann", "1", "a");
  // They leave the call for a moment, and publish one thing after the other.
  expect(live([[before]], [[]], [[person("ann", "2")]], [[person("ann", "2", "b")]])).toEqual([]);
  // All of that within one state.
  expect(live([[before]], [[person("ann", "2", "b")]])).toEqual([]);
  // Their old connection is still there.
  expect(live([[before]], [[before, person("ann", "2", "b")]])).toEqual([]);
  // Back on the node with everything the same, but published once more.
  const none = { ...before, shares: [] };
  expect(live([[before]], [[none]], [[person("ann", "1")]], [[before]])).toEqual([]);
});

test("someone who comes back much later is new", () => {
  expect(
    live(
      [[person("ann", "1", "a")]],
      [[]],
      [[person("ann", "2")], true, 60],
      [[person("ann", "2", "b")]],
    ),
  ).toEqual([3]);
});

test("nobody is new when our own connection recovers, however long that takes", () => {
  const before = person("ann", "1", "a");
  const after = person("ann", "2", "b");
  expect(
    live([[before]], [[], false], [[], false, 600], [[], true], [[person("ann", "2")]], [[after]]),
  ).toEqual([]);
  expect(live([[before]], [[], false, 600], [[before], false], [[before]])).toEqual([]);
});
