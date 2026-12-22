import type { Member } from "./types";

/** Replaces the selection through the browser, so undo keeps working. */
export function insert(node: HTMLTextAreaElement, text: string) {
  node.focus();
  if (!document.execCommand("insertText", false, text)) {
    node.setRangeText(text, node.selectionStart, node.selectionEnd, "end");
    node.dispatchEvent(new InputEvent("input", { bubbles: true }));
  }
}

/** Wraps the selection in a mark, or unwraps it when it already is. */
export function wrap(node: HTMLTextAreaElement, mark: string) {
  const { value, selectionStart: from, selectionEnd: to } = node;
  const n = mark.length;
  const selected = value.slice(from, to);
  const single = mark.length === 1;
  const outside =
    value.slice(from - n, from) === mark &&
    value.slice(to, to + n) === mark &&
    !(single && (value[from - 2] === mark) !== (value[from - 3] === mark));
  node.focus();
  if (outside) {
    node.setSelectionRange(from - n, to + n);
    insert(node, selected);
    node.setSelectionRange(from - n, to - n);
    return;
  }
  insert(node, mark + selected + mark);
  node.setSelectionRange(from + n, to + n);
}

/** Text that takes the place of what is between `from` and `to`, and what is selected then. */
interface Edit {
  from: number;
  to: number;
  text: string;
  select: [number, number];
}

function apply(node: HTMLTextAreaElement, { from, to, text, select }: Edit) {
  node.setSelectionRange(from, to);
  insert(node, text);
  node.setSelectionRange(...select);
}

const BLOCK = /```[^\n`]*\n([^]*?)\n?```\n?/g;

/**
 * Makes the selected lines a block of code, or takes away the block that they, or
 * the caret, are in. Null for part of a line, which isn't one.
 */
export function toggleBlock(value: string, from: number, to: number): Edit | null {
  for (const { index, 0: block, 1: code } of value.matchAll(BLOCK)) {
    const end = index + block.length;
    if (from < index || from >= end || to > end) continue;
    const tail = end < value.length && block.endsWith("\n") ? "\n" : "";
    return { from: index, to: end, text: code + tail, select: [index, index + code.length] };
  }
  const selected = value.slice(from, to);
  if (!selected.includes("\n")) return null;
  const lead = from && value[from - 1] !== "\n" ? "\n" : "";
  const start = from + lead.length + 4;
  return {
    from,
    to,
    text: `${lead}\`\`\`\n${selected}\n\`\`\`\n`,
    select: [start, start + selected.length],
  };
}

/** Blocks, also on one line or without an end, and `code`. */
const CODE = /```[^]*?(?:```|$)|`[^`\n]*`/g;

/** `Code` can't go on in the next line, so a new line in it makes it a block. Null elsewhere. */
export function splitCode(value: string, at: number): Edit | null {
  for (const { index: from, 0: code } of value.matchAll(CODE)) {
    const to = from + code.length;
    if (at <= from || at >= to) continue;
    if (code.startsWith("```")) return null;
    const before = value.slice(from + 1, at);
    const lead = from && value[from - 1] !== "\n" ? "\n" : "";
    const head = `${lead}\`\`\`\n${before && `${before}\n`}`;
    const tail = to < value.length && value[to] !== "\n" ? "\n" : "";
    const caret = from + head.length;
    const text = `${head}${value.slice(at, to - 1)}\n\`\`\`${tail}`;
    return { from, to, text, select: [caret, caret] };
  }
  return null;
}

/** Whether a block of code was begun before the caret, and not ended yet. */
export const inOpenBlock = (value: string, at: number) =>
  value.slice(0, at).split("```").length % 2 === 0 && !value.includes("```", at);

export function codeFormat(node: HTMLTextAreaElement) {
  const edit = toggleBlock(node.value, node.selectionStart, node.selectionEnd);
  if (edit) apply(node, edit);
  else wrap(node, "`");
}

/** Does what a new line needs, if that's more than a new line. */
export function newLine(node: HTMLTextAreaElement): boolean {
  const { value, selectionStart: at, selectionEnd } = node;
  const edit = at === selectionEnd ? splitCode(value, at) : null;
  if (edit) apply(node, edit);
  return !!edit;
}

/** Toggles "- " on every line the selection touches. */
export function listFormat(node: HTMLTextAreaElement) {
  const { value } = node;
  const from = value.lastIndexOf("\n", node.selectionStart - 1) + 1;
  const next = value.indexOf("\n", node.selectionEnd);
  const to = next === -1 ? value.length : next;
  const lines = value.slice(from, to).split("\n");
  const listed = lines.every((l) => l.startsWith("- "));
  node.setSelectionRange(from, to);
  insert(node, lines.map((l) => (listed ? l.slice(2) : `- ${l}`)).join("\n"));
}

const escaped = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** People type "@name"; the message carries "@[name](key)". Code stays as typed. */
export function encodeMentions(
  text: string,
  members: Member[],
  chosen: Map<string, string>,
): string {
  const known = new Map<string, string>();
  for (const { name, key } of members) {
    // An ambiguous name only works when it was picked from the list.
    known.set(name, known.has(name) ? "" : key);
  }
  for (const [name, key] of chosen) known.set(name, key);
  const names = [...known.keys()].filter((n) => known.get(n)).sort((a, b) => b.length - a.length);
  if (!names.length) return text;
  const pattern = new RegExp(
    `(^|[^\\p{L}\\p{N}@\\[])@(${names.map(escaped).join("|")})(?![\\p{L}\\p{N}_])`,
    "gu",
  );
  return text
    .split(/(```[\s\S]*?```|`[^`\n]+`)/)
    .map((part, i) =>
      i % 2
        ? part
        : part.replace(
            pattern,
            (_, lead, name) => `${lead}@[${name.replace(/\]/g, "")}](${known.get(name)})`,
          ),
    )
    .join("");
}

/** The reverse, for editing. Remembers the keys so they survive the round trip. */
export function decodeMentions(text: string, chosen: Map<string, string>): string {
  return text.replace(/@\[([^\]\n]{1,64})\]\(([A-Za-z0-9+/=_-]{8,128})\)/g, (_, name, key) => {
    chosen.set(name, key);
    return `@${name}`;
  });
}
