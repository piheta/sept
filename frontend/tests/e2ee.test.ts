import { expect, test } from "bun:test";

// The worker talks to its global scope, so the test plays the part of WebRTC.
const scope = globalThis as any;
scope.self = scope;
await import("../src/lib/e2ee.worker.ts");

type Frame = { type?: string; data: ArrayBuffer; getMetadata?(): { rtpTimestamp?: number } };

const newKey = () => crypto.getRandomValues(new Uint8Array(32)).buffer;
const setKey = (name: string, key: ArrayBuffer | null) => scope.onmessage({ data: { name, key } });
const frame = (size: number, type?: string): Frame => ({
  type,
  data: new Uint8Array(size).map((_, i) => i * 7 + size).buffer,
});
/** Every other one is as in Safari before 26, which has its time in another place. */
const sound = (size: number, at: number) => ({
  ...frame(size),
  getMetadata: () => (size % 20 ? {} : { rtpTimestamp: at }),
  timestamp: at,
});
const copy = (f: Frame): Frame => ({ ...f, data: f.data.slice(0) });
const hex = (frames: Frame[]) => frames.map((f) => Buffer.from(f.data).toString("hex"));

async function run(op: "encrypt" | "decrypt", key: string, frames: Frame[], another = "") {
  const out: Frame[] = [];
  await new Promise<void>((close) => {
    const readable = new ReadableStream({
      start(controller) {
        for (const f of frames) controller.enqueue(copy(f));
        controller.close();
      },
    });
    const writable = new WritableStream({ write: (f) => void out.push(f), close });
    const next = {} as MessagePort;
    scope.onrtctransform({ transformer: { options: { op, key, next }, readable, writable } });
    if (another) next.onmessage!({ data: another } as MessageEvent);
  });
  return out;
}

const plain = [frame(500, "key"), frame(200, "delta"), frame(2, "delta"), frame(0, "empty")];

test("the worker never rests while it has a key", () => {
  const timers = new Set<unknown>();
  const { setInterval: begin, clearInterval: end } = scope;
  scope.setInterval = () => (timers.add((scope.last = {})), scope.last);
  scope.clearInterval = (timer: unknown) => timers.delete(timer);
  const running = (name: string, key: ArrayBuffer | null) => (setKey(name, key), timers.size);
  expect(running("a", newKey())).toBe(1);
  expect(running("b", newKey())).toBe(1);
  expect(running("a", null)).toBe(1);
  expect(running("b", null)).toBe(0);
  Object.assign(scope, { setInterval: begin, clearInterval: end });
});

test("a line that is used again takes the key of its next share", async () => {
  for (const name of ["first", "second"]) setKey(name, newKey());
  const sealed = await run("encrypt", "first", plain, "second");
  expect(hex(await run("decrypt", "second", sealed))).toEqual(hex(plain));
  expect(await run("decrypt", "second", sealed, "first")).toEqual([]);
});

test("frames survive the round trip, and only with the right key", async () => {
  const key = newKey();
  setKey("a", key);
  setKey("b", newKey());
  const sealed = await run("encrypt", "a", plain);
  expect(await run("decrypt", "b", sealed)).toEqual([]);
  expect(await run("decrypt", "unknown", sealed)).toEqual([]);
  expect(await run("encrypt", "unknown", plain)).toEqual([]);
  expect(hex(await run("decrypt", "a", sealed))).toEqual(hex(plain));
});

test("each sound comes again three packets later, in the form that browsers take apart", async () => {
  setKey("a", newKey());
  const sounds = [40, 50, 60, 70, 80].map((size, n) => sound(size, 2 ** 32 - 960 + n * 960));
  const out = await run("decrypt", "a", await run("encrypt", "a", sounds));
  const [first, , third, fourth, fifth] = hex(out);
  const [a, b, c, d, e] = hex(sounds);
  // 6f is Opus, ef is Opus with more behind it. Then come how old it is and its size.
  expect(first).toBe("6f" + a);
  expect(third).toBe("6f" + c);
  expect(fourth).toBe("ef" + ((2880 << 10) | 40).toString(16).padStart(6, "0") + "6f" + a + d);
  expect(fifth).toBe("ef" + ((2880 << 10) | 50).toString(16).padStart(6, "0") + "6f" + b + e);
});

test("what is said isn't readable on the way", async () => {
  setKey("a", newKey());
  setKey("b", newKey());
  const sealed = await run("encrypt", "a", plain);
  expect(Buffer.from(sealed[0].data).includes(Buffer.from(plain[0].data, 12, 28))).toBe(false);
  const again = await run("encrypt", "b", [plain[0], plain[0]]);
  expect(hex(again)[0]).not.toBe(hex(again)[1]);
});

test("changed frames are dropped", async () => {
  setKey("a", newKey());
  const [sealed] = await run("encrypt", "a", plain);
  const size = sealed.data.byteLength;
  for (const at of [0, 20, size - 3, size - 1]) {
    const bad = copy(sealed);
    new Uint8Array(bad.data)[at] ^= 1;
    expect(await run("decrypt", "a", [bad])).toEqual([]);
  }
  expect(await run("decrypt", "a", [frame(3), frame(400, "key")])).toEqual([]);
  expect((await run("decrypt", "a", [sealed])).length).toBe(1);
});

test("several lines can send with one key, but never the same counter", async () => {
  setKey("a", newKey());
  const both = await Promise.all([run("encrypt", "a", plain), run("encrypt", "a", plain)]);
  const counter = (f: Frame) => new DataView(f.data).getUint32(f.data.byteLength - 5);
  expect(new Set(both.flat().map(counter)).size).toBe(2 * plain.length);
  // Someone who moves from one to the other misses nothing.
  expect((await run("decrypt", "a", both[0])).length).toBe(plain.length);
  expect((await run("decrypt", "a", both[1])).length).toBe(plain.length);
});

test("frames play once, in any order, but not when they are old", async () => {
  setKey("a", newKey());
  const sealed = await run(
    "encrypt",
    "a",
    Array.from({ length: 3000 }, () => frame(60, "delta")),
  );
  const swapped = [sealed[1], sealed[0], sealed[3], sealed[2]];
  expect((await run("decrypt", "a", swapped)).length).toBe(4);
  expect(await run("decrypt", "a", swapped)).toEqual([]);
  expect((await run("decrypt", "a", sealed.slice(-1))).length).toBe(1);
  expect(await run("decrypt", "a", sealed.slice(4, 900))).toEqual([]); // never played, but long past
  expect((await run("decrypt", "a", sealed.slice(2000))).length).toBe(999);
});
