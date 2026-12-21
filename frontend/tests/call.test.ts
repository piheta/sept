import { expect, test } from "bun:test";
import { arrange } from "../src/lib/grid";
import { cameraQuality, feed, newSlot, type Line } from "../src/lib/media";

const view = { width: 780, height: 500 };

test("tiles never overlap or leave the view, and the big ones are equal", () => {
  for (const [big, screens, people] of [
    [1, 0, 0],
    [1, 2, 6],
    [7, 0, 0],
    [2, 0, 3],
    [11, 0, 0],
  ]) {
    const { boxes, width } = arrange(big, screens, people, view, 16 / 9);
    expect(boxes.length).toBe(big + screens + people);
    expect(width).toBe(view.width);
    expect(new Set(boxes.slice(0, big).map((b) => `${b.width}x${b.height}`)).size).toBe(1);
    for (const [i, a] of boxes.entries()) {
      expect(a.x >= 0 && a.y >= 0).toBe(true);
      expect(a.x + a.width <= view.width && a.y + a.height <= view.height).toBe(true);
      for (const b of boxes.slice(i + 1)) {
        const apart =
          a.x + a.width <= b.x ||
          b.x + b.width <= a.x ||
          a.y + a.height <= b.y ||
          b.y + b.height <= a.y;
        expect(apart).toBe(true);
      }
    }
  }
});

test("a long strip scrolls instead of shrinking", () => {
  const { boxes, width } = arrange(1, 0, 20, view, 16 / 9);
  expect(width).toBeGreaterThan(view.width);
  expect(boxes[1].x).toBe(0);
  expect(boxes[20].width).toBe(64);
  expect(boxes[20].x + boxes[20].width).toBe(width);
});

test("a camera is as sharp as others show it", () => {
  expect(cameraQuality("me", ["", "me", "all"], 20)).toBe("large"); // someone made it large
  expect(cameraQuality("me", ["", "all"], 3)).toBe("large");
  expect(cameraQuality("me", ["you", "all"], 10)).toBe("medium");
  expect(cameraQuality("me", ["all"], 13)).toBe("small");
  expect(cameraQuality("me", ["", "you"], 3)).toBe("small"); // only in the strip, or not at all
});

test("a limit that didn't work is set again", async () => {
  globalThis.MediaStream ??= class {
    id = "share";
  } as unknown as typeof MediaStream;
  let refuse = true;
  const set: (number | undefined)[] = [];
  const track = { getSettings: () => ({ width: 1280, height: 720 }) } as MediaStreamTrack;
  const sender = {
    track,
    getParameters: () => ({ encodings: [{}] }),
    setParameters: async ({ encodings }: RTCRtpSendParameters) => {
      if (refuse) throw new Error("busy");
      set.push(encodings[0].maxBitrate);
    },
  };
  const line = { audio: { sender: { track: null } }, video: { sender } } as unknown as Line;
  const slot = { ...newSlot("camera"), video: track, quality: "small" as const };
  const { warn } = console;
  console.warn = () => {};
  await feed(line, slot);
  console.warn = warn;
  expect(set).toEqual([]);
  refuse = false;
  await feed(line, slot);
  await feed(line, slot);
  expect(set).toEqual([150_000]);
});
