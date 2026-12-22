import { expect, test } from "bun:test";
import { inOpenBlock, splitCode, toggleBlock } from "../src/lib/editor";
import { highlight } from "../src/lib/highlight";

/** Does an edit where "|" marks the caret, or both ends of the selection. */
function edited(text: string, edit: (value: string, from: number, to: number) => unknown) {
  const from = text.indexOf("|");
  const to = Math.max(from, text.lastIndexOf("|") - 1);
  const value = text.replaceAll("|", "");
  const change = edit(value, from, to) as ReturnType<typeof toggleBlock>;
  if (!change) return null;
  const after = value.slice(0, change.from) + change.text + value.slice(change.to);
  const [start, end] = change.select;
  const caret = start === end ? "|" : `|${after.slice(start, end)}|`;
  return after.slice(0, start) + caret + after.slice(end);
}

test("several lines become a block, and lines again", () => {
  expect(edited("|one\ntwo|", toggleBlock)).toBe("```\n|one\ntwo|\n```\n");
  expect(edited("```\n|one\ntwo|\n```\n", toggleBlock)).toBe("|one\ntwo|");
  expect(edited("look: |one\ntwo|", toggleBlock)).toBe("look: \n```\n|one\ntwo|\n```\n");
  expect(edited("a\n```go\none|\n```\nb", toggleBlock)).toBe("a\n|one|\nb");
  expect(edited("|one|", toggleBlock)).toBeNull();
  expect(edited("```\none\n```\n|", toggleBlock)).toBeNull();
});

test("a new line in code makes it a block", () => {
  const split = (text: string) => edited(text, (value, at) => splitCode(value, at));
  expect(split("`|`")).toBe("```\n|\n```");
  expect(split("`one|`")).toBe("```\none\n|\n```");
  expect(split("see `one|two` there")).toBe("see \n```\none\n|two\n```\n there");
  expect(split("`one` and| more")).toBeNull();
  expect(split("`one|\ntwo`")).toBeNull();
  expect(split("```\none|\n```")).toBeNull();
  expect(split("|")).toBeNull();
  expect(split("```|```")).toBeNull();
  expect(split("```js|```")).toBeNull();
  expect(split("```one| two``` and `three`")).toBeNull();
  expect(split("```js\nconst a = `b|`")).toBeNull();
  expect(split("```js\na\n``` `b|`")).toBe("```js\na\n``` \n```\nb\n|\n```");
});

test("enter only adds a line in a block that isn't closed", () => {
  expect(inOpenBlock("```js", 5)).toBe(true);
  expect(inOpenBlock("```js\none\n```", 9)).toBe(false);
  expect(inOpenBlock("```js\none\n```", 13)).toBe(false);
  expect(inOpenBlock("one", 3)).toBe(false);
});

const kinds = (code: string, language = "") =>
  highlight(code, language)
    .filter((p) => p.kind)
    .map((p) => `${p.kind}:${p.text.trim()}`);

test("code is coloured by its language", () => {
  expect(kinds('const a = "x // y"; // hi', "ts")).toEqual([
    "keyword:const",
    'string:"x // y"',
    "comment:// hi",
  ]);
  expect(kinds("def f(x):\n  return 'a' # b", "python")).toEqual([
    "keyword:def",
    "name:f",
    "keyword:return",
    "string:'a'",
    "comment:# b",
  ]);
  expect(kinds("SELECT id FROM t WHERE n = 5", "sql")).toHaveLength(4);
  expect(kinds("fn f<'a>(x: &'a str) -> char { 'x' }", "rust")).toEqual([
    "keyword:fn",
    "string:'x'",
  ]);
  expect(kinds("const a = 1", "klingon")).toEqual([]);
});

test("a language that nobody named is guessed, and prose stays plain", () => {
  for (const [code, first] of [
    ['{"a": [1, true]}', 'name:"a"'],
    ["func main() {\n\tx := 1\n}", "keyword:func"],
    ["import os\nprint(os.name)", "keyword:import"],
    ["const f = (a) => a", "keyword:const"],
    ["<b class='x'>hi</b>", "keyword:<b"],
    ["$ git push", ""],
    ["#include <stdio.h>\nint main() {}", "keyword:#include"],
    ["public class A {\n}", "keyword:public"],
    ["class A(B):\n  pass", "keyword:class"],
    ["for i in range(3):\n    print(i)", "keyword:for"],
    ["from a.b import c, d as e", "keyword:from"],
    ["import { a } from 'b';", "keyword:import"],
    ["if (a) { b(); }", "keyword:if"],
    ["const a: number[] = []", "keyword:const"],
    ["function f(a) {\n}", "keyword:function"],
    ["SELECT id FROM t", "keyword:SELECT"],
    ["select id from t where n = 5;", "keyword:select"],
    ["cd src\nexport A=1", "keyword:cd"],
    ['echo "hi"', "keyword:echo"],
  ])
    expect(kinds(code)[0] ?? "").toBe(first);
  for (const text of [
    "let me know if it's for you",
    "error: nothing to do\nat line 5",
    "a\nb",
    "Select one of the options from the menu, it's 3 clicks",
    "delete from the list what you don't need",
    "update your app, then restart it",
    "class starts at 9:",
    "import the photos, then we can talk",
    "for everyone in the group:",
    "echo from the other room isn't great",
    "git is 20 years old",
    "$ 20 for 2",
    "the public class is at 9 (bring 2 chairs)",
    "the function we use (see 3 above)",
    "Settings => Connection, it's the 2nd",
    "package arrived",
  ])
    expect(kinds(text)).toEqual([]);
});

test("no text is lost, and none takes long", () => {
  const names = "json html go rust py sql c sh js css ruby lua yaml".split(" ");
  const pieces = [
    '"',
    "'",
    "`",
    "/*",
    "<!--",
    "\\",
    '\\"',
    "a",
    "a-",
    "a:",
    " ",
    "\n",
    "#",
    "import ",
    "{ ",
    "def :",
  ];
  const started = performance.now();
  for (const piece of pieces) {
    const text = piece.repeat(Math.ceil(16_000 / piece.length));
    for (const code of [text, `import ${text}!`, `x${text}`])
      for (const name of ["", ...names])
        expect(
          highlight(code, name)
            .map((p) => p.text)
            .join("") === code,
        ).toBe(true);
  }
  expect(performance.now() - started).toBeLessThan(3000);
});
