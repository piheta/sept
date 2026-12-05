import { expect, test } from "bun:test";
import { middle } from "../src/lib/picture";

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
