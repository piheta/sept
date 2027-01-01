import { describe, expect, test } from "bun:test";
import { follow, opening } from "../src/lib/popout";
import type { CallStatus, Participant, Share } from "../src/lib/types";

const person = (key: string, ...shares: Share[]): Participant => ({
  session: `${key}-session`,
  key,
  device: key,
  muted: false,
  deafened: false,
  view: "",
  most: "",
  shares,
});
const screen = (id: string): Share => ({ id, kind: "screen" });
const camera = (id: string): Share => ({ id, kind: "camera" });

/** A call in which we watch every screen and camera of these people. */
const call = (status: CallStatus, ...people: Participant[]) => ({
  status,
  people,
  watching: people.flatMap((p) => p.shares.map((s) => s.id)),
});

const connected = (...people: Participant[]) => call("connected", ...people);
const away = call("reconnecting");
const gone = connected(person("ann"));

/** Plays one state of the call after another, and gives what Ann's window shows, or "closed". */
function play(...states: [now: ReturnType<typeof call>, seconds?: number][]) {
  const shown = { id: "old", owner: "ann", lost: false, waiting: 0 };
  let now = 1_000_000;
  for (const [state, seconds = 1] of states) {
    now += seconds * 1000;
    if (!follow(shown, state, [shown.id, "taken"], now)) return "closed";
  }
  return shown.id;
}

describe("a window opens", () => {
  test("in the shape of its picture", () => {
    expect(opening({ width: 2560, height: 1440 }, false)).toEqual({ width: 960, height: 540 });
    expect(opening({ width: 900, height: 1600 }, false)).toEqual({ width: 540, height: 960 });
  });

  test("small if it goes on top of everything else", () => {
    expect(opening({ width: 2560, height: 1440 }, true)).toEqual({ width: 480, height: 270 });
    expect(opening({ width: 900, height: 1600 }, true)).toEqual({ width: 270, height: 480 });
  });

  test("before anyone knows the size of the picture", () => {
    const usual = { width: 480, height: 270 };
    for (const unknown of [{}, { width: 0, height: 0 }, { width: 640, height: 0 }])
      expect(opening(unknown, true)).toEqual(usual);
  });
});

describe("while we're connected, the window of a screen", () => {
  test("stays as long as we watch it", () => {
    expect(play([connected(person("ann", screen("old")))])).toBe("old");
  });

  test("closes when the screen ends", () => {
    expect(play([gone])).toBe("closed");
  });

  test("doesn't move on to the next screen of the same person", () => {
    expect(play([connected(person("ann", screen("new")))])).toBe("closed");
  });

  test("closes when we leave the call", () => {
    expect(play([call("idle")])).toBe("closed");
  });
});

describe("after a lost connection, the window of a screen", () => {
  test("holds on until we're back, however long that takes", () => {
    expect(play([away], [away, 600])).toBe("old");
  });

  test("shows the screen again under its new id", () => {
    expect(play([away], [gone], [connected(person("ann", screen("new"))), 40])).toBe("new");
  });

  test("gives up on a screen that doesn't come back", () => {
    expect(play([away], [gone], [gone, 45])).toBe("old");
    expect(play([away], [gone], [gone, 46])).toBe("closed");
  });

  test("doesn't wait longer because something else changes in the call", () => {
    expect(play([away], [gone], [gone, 20], [gone, 20], [gone, 20])).toBe("closed");
  });

  test("waits from the start after the connection is lost again", () => {
    expect(play([away], [gone], [gone, 40], [away], [gone], [gone, 40])).toBe("old");
  });

  test("closes when the screen ends after it was back", () => {
    const back = connected(person("ann", screen("new")));
    expect(play([away], [back], [gone])).toBe("closed");
  });

  test("leaves a screen alone that another window shows", () => {
    expect(play([away], [connected(person("ann", screen("taken")))])).toBe("old");
    const both = connected(person("ann", screen("taken"), screen("new")));
    expect(play([away], [both])).toBe("new");
  });

  test("never shows someone else's screen, or a camera", () => {
    const others = connected(person("bob", screen("new")), person("ann", camera("face")));
    expect(play([away], [others])).toBe("old");
  });

  test("closes when we give up on the call", () => {
    expect(play([away], [call("idle")])).toBe("closed");
  });
});
