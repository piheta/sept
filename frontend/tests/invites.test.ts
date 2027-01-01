import { expect, mock, test } from "bun:test";
import type { Inline } from "../src/lib/markdown";

// Only Vite can find the pictures of emotes.
void mock.module("../src/lib/emotes", () => ({ emotes: new Map() }));
const { parse, plain } = await import("../src/lib/markdown");

const code = "ABCDEFGHIJKLMNOPQRSTUVW234";
const short = `sept://join/${code}`;
const long = `${short}@a_token~pin@sept.example.com:7378`;

const text = (nodes: Inline[]): string =>
  nodes
    .map((n) => {
      if (n.type === "invite") return "#";
      return "children" in n ? text(n.children) : "text" in n ? n.text : "";
    })
    .join("");

/** The lines of a text as they show, with "#" for an invite in a line, and a list for a card. */
const shown = (src: string) =>
  parse(src).flatMap((b): (string | string[])[] => {
    if (b.type === "invite") return [[b.link]];
    if (b.type === "code" || b.type === "plain") return [b.text];
    if (b.type === "heading") return [text(b.children)];
    return (b.type === "list" ? b.items : b.lines).map(text);
  });

test("an invite shows as a card, without what it ends a line with", () => {
  for (const link of [short, long]) {
    expect(shown(link)).toEqual([[link]]);
    expect(shown(`join us: ${link}`)).toEqual(["join us: ", [link]]);
    expect(shown(`hey\n${link}\nsee you`)).toEqual(["hey", [link], "see you"]);
    expect(shown(`${link} ${link}`)).toEqual([[link], [link]]);
  }
});

test("where other words follow, a short text stands for it", () => {
  for (const link of [short, long]) {
    expect(shown(`is ${link}, still good?`)).toEqual(["is #, still good?", [link]]);
    expect(shown(`(${link}).`)).toEqual(["(#).", [link]]);
    expect(shown(`${short} or ${link}`)).toEqual(["# or #", [short], [link]]);
    expect(shown(`- one: ${link}\n- two`)).toEqual(["one: #", "two", [link]]);
  }
});

test("one in bold, italics or a list has a card as well", () => {
  for (const link of [short, long]) {
    for (const mark of ["**", "*", "__", "~~"])
      expect(shown(`now ${mark}${link}${mark}`)).toEqual(["now #", [link]]);
    expect(shown(`__**${link}**__`)).toEqual(["#", [link]]);
    expect(shown(`- **${link}**`)).toEqual(["#", [link]]);
    expect(shown(`**||${link}||**`)).toEqual(["#"]);
  }
});

test("there is no card in a quote, a spoiler or a heading, and nothing at all in code", () => {
  for (const link of [short, long]) {
    expect(shown(`> ${link}`)).toEqual(["#"]);
    expect(shown(`||${link}||`)).toEqual(["#"]);
    expect(shown(`# ${link}`)).toEqual(["#"]);
    expect(shown(`\`${link}\``)).toEqual([link]);
    expect(shown(`\`\`\`\n${link}\n\`\`\``)).toEqual([link]);
  }
});

test("what only looks like an invite stays as it is", () => {
  for (const src of [
    "sept://join/",
    "sept://join/ABC",
    `${short}X`,
    `${short}@`,
    `${short}@${"a".repeat(401)}`,
    `https://example.com/${code}`,
    `x${short}`,
  ])
    expect(shown(src)).toEqual([src]);
});

test("a line of plain text has no link in it", () => {
  for (const link of [short, long]) {
    expect(plain(link)).toBe("server invite");
    expect(plain(`is **${link}** good? (${link}).`)).toBe(
      "is server invite good? (server invite).",
    );
    expect(plain(`||${link}|| no`)).toBe("▮▮▮ no");
  }
});
