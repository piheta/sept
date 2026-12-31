import { expect, test } from "bun:test";
import type { Inline } from "../src/lib/markdown";
import { partsOf } from "../src/lib/parts";

test("a text has as many parts as there are lines and marks", () => {
  const word: Inline = { type: "text", text: "hello" };
  const both: Inline = { type: "bold", children: [word, { type: "italic", children: [word] }] };
  expect(partsOf([{ type: "paragraph", lines: [[word, word]] }])).toBe(1);
  expect(partsOf([{ type: "paragraph", lines: [[word, both], [], [word]] }])).toBe(5);
  const items = Array.from({ length: 100 }, () => [both]);
  expect(partsOf([{ type: "list", ordered: false, start: 1, items }])).toBe(300);
  expect(partsOf([{ type: "heading", children: [word] }])).toBe(1);
});

test("colours and the box count for code", () => {
  const code = (text: string) => partsOf([{ type: "code", language: "js", text }]);
  expect(code("hello")).toBe(11);
  expect(code("1 ".repeat(1000))).toBeGreaterThan(1000);
});
