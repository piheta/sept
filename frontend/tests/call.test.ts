import { expect, test } from "bun:test";
import { arrange } from "../src/lib/grid";
import {
  askAgain,
  cameraSizes,
  feed,
  newSlot,
  startFast,
  tuneSound,
  type Line,
} from "../src/lib/media";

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
  const sizes = (...views: string[]) =>
    cameraSizes(
      "me",
      views.map((view) => ({ view, most: "" })),
    );
  const none = (n: number) => Array(n).fill("");
  expect(sizes("me", "all", ...none(18))).toEqual(["large"]); // someone made it large
  expect(sizes("", "all")).toEqual(["large"]);
  expect(sizes("you", "all", ...none(7))).toEqual(["medium"]);
  expect(sizes("all", ...none(11))).toEqual(["small"]);
  expect(sizes("", "you")).toEqual(["small"]); // only in the strip, or not at all
});

test("whoever has a slow line gets a smaller camera, and nobody else", () => {
  const all = { view: "all", most: "" } as const;
  expect(cameraSizes("me", [{ view: "all", most: "medium" }])).toEqual(["medium"]);
  expect(cameraSizes("me", [all, { view: "all", most: "medium" }])).toEqual(["large", "medium"]);
  expect(cameraSizes("me", [all, { view: "", most: "small" }])).toEqual(["large", "small"]);
  expect(
    cameraSizes("me", [
      { view: "", most: "" },
      { view: "", most: "medium" },
    ]),
  ).toEqual(["small"]);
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

test("a stream is sent in stereo, a voice isn't, and nothing else changes", () => {
  const audio = (mid: string, fmtp: string) =>
    `m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:${mid}\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 ${fmtp}\r\n`;
  const video = "m=video 9 UDP/TLS/RTP/SAVPF 98\r\na=mid:1\r\na=fmtp:98 profile-id=0\r\n";
  const plain = "minptime=10;useinbandfec=1";
  const sdp = ["v=0\r\n", audio("0", plain), video, audio("2", plain)].join("");
  const kindOf = (mid?: string) => (mid === "2" ? "screen" : "voice");
  const tuned = tuneSound(sdp, kindOf);
  const wanted = [`${plain};maxaveragebitrate=64000`, `${plain};stereo=1;maxaveragebitrate=128000`];
  expect(tuned).toBe(["v=0\r\n", audio("0", wanted[0]), video, audio("2", wanted[1])].join(""));
  // What the other side asked for makes room for our own.
  expect(tuneSound(tuned, () => "voice")).not.toContain("stereo");
  expect(tuneSound(tuned, kindOf)).toBe(tuned);
});

test("lost sound is asked for again, and only the picture we send gets a faster start", () => {
  const sound = "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=rtpmap:111 opus/48000/2\r\n";
  const picture = (hint = "") =>
    `m=video 9 UDP/TLS/RTP/SAVPF 98 100\r\na=rtpmap:98 VP9/90000\r\na=fmtp:98 profile-id=0${hint}\r\n` +
    "a=rtpmap:100 VP9/90000\r\na=fmtp:100 profile-id=2\r\n";
  expect(askAgain(sound + picture())).toBe(`${sound}a=rtcp-fb:111 nack\r\n${picture()}`);
  expect(startFast(sound + picture())).toBe(sound + picture(";x-google-start-bitrate=1500"));
});
