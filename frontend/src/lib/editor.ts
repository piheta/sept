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

export function codeFormat(node: HTMLTextAreaElement) {
  const selected = node.value.slice(node.selectionStart, node.selectionEnd);
  if (!selected.includes("\n")) return wrap(node, "`");
  const from = node.selectionStart;
  const lead = from && node.value[from - 1] !== "\n" ? "\n" : "";
  insert(node, `${lead}\`\`\`\n${selected}\n\`\`\`\n`);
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
