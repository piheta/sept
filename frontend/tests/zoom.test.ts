import { expect, test } from "bun:test";
import { wheeled, whole, Zoom, type View } from "../src/lib/zoom";

const room = { width: 900, height: 600 };
const photo = new Zoom({ width: 3600, height: 1800 }, room);

/** Which part of the picture is at a point, from 0 to 1 across and down. */
function under(zoom: Zoom, view: View, at: { x: number; y: number }) {
  const { width, height } = zoom.size(view);
  return [(at.x - view.x) / width + 0.5, (at.y - view.y) / height + 0.5];
}

test("a picture that fits is scaled down, never up", () => {
  expect(photo.size(whole)).toEqual({ width: 900, height: 450 });
  expect(photo.frame(whole)).toEqual({ width: 900, height: 450 });
  expect(new Zoom({ width: 40, height: 30 }, room).size(whole)).toEqual({ width: 40, height: 30 });
});

test("the frame grows with the picture until there's no more room", () => {
  const small = new Zoom({ width: 300, height: 100 }, room);
  expect(small.frame(small.to(whole, 2))).toEqual({ width: 600, height: 200 });
  expect(small.frame(small.to(whole, 4))).toEqual({ width: 900, height: 400 });
  expect(small.frame(small.to(whole, 8))).toEqual({ width: 900, height: 600 });
});

test("what is under the pointer stays there", () => {
  const at = { x: 310, y: -120 };
  const near = photo.to(whole, 3, at);
  const nearer = photo.to(near, 5, at);
  for (const view of [near, nearer]) {
    const [x, y] = under(photo, view, at);
    expect(x).toBeCloseTo(under(photo, whole, at)[0]);
    expect(y).toBeCloseTo(under(photo, whole, at)[1]);
  }
});

test("a picture can't be lost off screen", () => {
  const near = photo.to(whole, 2);
  const far = photo.move(near, 1e6, -1e6);
  const size = photo.size(far);
  const frame = photo.frame(far);
  expect(far.x).toBe((size.width - frame.width) / 2);
  expect(far.y).toBe(-(size.height - frame.height) / 2);
  expect(photo.move(whole, 50, 50)).toEqual(whole);
  // Making it smaller in a corner brings it back to the middle.
  expect(photo.to(far, 1, { x: 400, y: 200 })).toEqual(whole);
});

test("it gets neither smaller than what fits nor endlessly large", () => {
  expect(photo.to(whole, 0.1)).toEqual(whole);
  expect(photo.to(whole, 1e9).scale).toBe(8);
  // Of a long strip, each detail can still be seen.
  const strip = new Zoom({ width: 45_000, height: 300 }, room);
  expect(strip.to(whole, 1e9).scale).toBe(100);
});

test("a double click goes closer and back", () => {
  const at = { x: -200, y: 60 };
  const near = photo.toggle(whole, at);
  expect(near.scale).toBe(4); // its own size
  expect(under(photo, near, at)[0]).toBeCloseTo(under(photo, whole, at)[0]);
  expect(photo.toggle(near, at)).toEqual(whole);
  expect(photo.toggle(photo.to(whole, 1.2), at)).toEqual(whole);
  // One that is shown in its own size already gets larger too.
  expect(new Zoom({ width: 40, height: 30 }, room).toggle(whole, { x: 0, y: 0 }).scale).toBe(2);
});

test("the wheel goes closer upwards, in steps that don't jump", () => {
  expect(wheeled({ deltaY: -100, ctrlKey: false })).toBeCloseTo(1.22);
  expect(wheeled({ deltaY: 100, ctrlKey: false })).toBeCloseTo(1 / 1.22);
  expect(wheeled({ deltaY: -5, ctrlKey: true })).toBeCloseTo(1.05);
  expect(wheeled({ deltaY: -5000, ctrlKey: true })).toBeLessThan(1.3);
});
