import { expect, test } from "bun:test";
import { inOrder } from "../src/lib/lists";

const list = (...ids: string[]) => ids.map((id) => ({ id }));

test("servers follow the order chosen on this device", () => {
  expect(inOrder(list("a", "b", "c"), ["c", "a", "b"])).toEqual(list("c", "a", "b"));
});

test("servers the order doesn't name yet come last, in their own order", () => {
  expect(inOrder(list("new1", "a", "new2", "b"), ["b", "a"])).toEqual(
    list("b", "a", "new1", "new2"),
  );
  expect(inOrder(list("a", "b"), [])).toEqual(list("a", "b"));
});

test("servers that are gone are skipped", () => {
  expect(inOrder(list("a", "c"), ["c", "gone", "a"])).toEqual(list("c", "a"));
});
