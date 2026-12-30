import { expect, test } from "bun:test";
import { middle, stillSize } from "../src/lib/picture";

test("pictures are cut to the shape they are shown in", () => {
  const square = { width: 256, height: 256 };
  expect(middle({ width: 3000, height: 2000 }, square)).toEqual({
    x: 500,
    y: 0,
    width: 2000,
    height: 2000,
  });
  expect(middle({ width: 100, height: 400 }, { width: 200, height: 50 })).toEqual({
    x: 0,
    y: 187.5,
    width: 100,
    height: 25,
  });
  expect(middle(square, square)).toEqual({ x: 0, y: 0, ...square });
});

test("the picture of a screen fits its card, and nobody can read normal text in there", () => {
  const size = (width: number, height: number, ratio = 1) => stillSize({ width, height }, ratio);
  expect(size(1920, 1080)).toEqual({ width: 320, height: 180 });
  expect(size(3024, 1890, 2)).toEqual({ width: 288, height: 180 });
  expect(size(1000, 3000)).toEqual({ width: 60, height: 180 });
  // A small window gets a smaller picture, or its text would stay large enough.
  expect(size(640, 480)).toEqual({ width: 160, height: 120 });
  expect(size(1280, 960, 2)).toEqual({ width: 160, height: 120 });
});
