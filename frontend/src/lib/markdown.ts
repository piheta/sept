import { emotes } from "./emotes";
import { safeUrl } from "./platform";

type Wrap = "bold" | "italic" | "underline" | "strike" | "spoiler";

export type Inline =
  | { type: "text"; text: string }
  | { type: Wrap; children: Inline[] }
  | { type: "code"; text: string }
  | { type: "link"; href: string; children: Inline[] }
  /** A link into a server, where there is no room for a card. */
  | { type: "invite"; link: string }
  | { type: "emote"; name: string; url: string }
  | { type: "mention"; key: string; name: string };

export type Block =
  | { type: "paragraph"; lines: Inline[][] }
  | { type: "heading"; children: Inline[] }
  | { type: "quote"; lines: Inline[][] }
  | { type: "list"; ordered: boolean; start: number; items: Inline[][] }
  | { type: "code"; language: string; text: string }
  /** A card for a link into a server. */
  | { type: "invite"; link: string }
  /** As it was typed. */
  | { type: "plain"; text: string };

const MENTION = /^@\[([^\]\n]{1,64})\]\(([A-Za-z0-9+/=_-]{8,128})\)/;
const MENTIONS = new RegExp(MENTION.source.slice(1), "g");
const EMOTE = /^:([A-Za-z0-9_]{1,32}):/;
const LINK = /^\[([^\]\n]+)\]\((https?:\/\/[^\s()]+(?:\([^\s()]*\)[^\s()]*)*)\)/;
const URL_TEXT = /^https?:\/\/[^\s<>"'`]+/;
/** A code, and the address of a node unless it's the official one. That can hold a token. */
const INVITE = /^sept:\/\/join\/[A-Z0-9]{26}(?:@[^\s<>"'`]{1,400}(?![^\s<>"'`])|(?![\w@]))/;
const INVITES = new RegExp(INVITE.source.slice(1), "g");
/** What stands for one in a line of text. */
export const INVITE_TEXT = "server invite";
const ITEM = /^\s{0,3}(?:[-*•]|(\d{1,4})[.)])\s+(.*)$/;
const MAX_DEPTH = 6;

const marks: [string, Wrap][] = [
  ["**", "bold"],
  ["__", "underline"],
  ["~~", "strike"],
  ["||", "spoiler"],
  ["*", "italic"],
  ["_", "italic"],
];

const wordy = (c: string | undefined) => c !== undefined && /[\p{L}\p{N}]/u.test(c);

/** Trailing punctuation belongs to the sentence, not to the address. */
function trimUrl(url: string): string {
  let end = url.replace(/[.,;:!?*_~|]+$/, "");
  while (end.endsWith(")") && end.split(")").length > end.split("(").length) end = end.slice(0, -1);
  return end;
}

/** Where the closing mark starts, or -1. */
function findClose(src: string, mark: string, from: number): number {
  let end = src.indexOf(mark, from);
  if (mark.length === 1) {
    while (end !== -1 && (src[end + 1] === mark || src[end - 1] === mark)) {
      end = src.indexOf(mark, end + 2);
    }
  } else {
    // In ***both***, the inner pair closes first.
    while (end !== -1 && src[end + mark.length] === mark[0]) end++;
  }
  return end !== -1 && !/\s/.test(src[end - 1]) ? end : -1;
}

export function parseInline(src: string, depth = 0): Inline[] {
  const out: Inline[] = [];
  let text = "";
  const push = (node: Inline) => {
    if (text) out.push({ type: "text", text });
    text = "";
    out.push(node);
  };

  let i = 0;
  scan: while (i < src.length) {
    const rest = src.slice(i);
    const char = src[i];

    if (char === "\\" && /[\\*_~|`:@[\]]/.test(src[i + 1] ?? "")) {
      text += src[i + 1];
      i += 2;
      continue;
    }
    if (char === "`") {
      const end = src.indexOf("`", i + 1);
      if (end > i + 1) {
        push({ type: "code", text: src.slice(i + 1, end) });
        i = end + 1;
        continue;
      }
    }
    if (char === "@") {
      const m = MENTION.exec(rest);
      if (m) {
        push({ type: "mention", name: m[1], key: m[2] });
        i += m[0].length;
        continue;
      }
    }
    if (char === ":") {
      const m = EMOTE.exec(rest);
      const url = m && emotes.get(m[1]);
      if (m && url) {
        push({ type: "emote", name: m[1], url });
        i += m[0].length;
        continue;
      }
    }
    if (char === "[" && depth < MAX_DEPTH) {
      const m = LINK.exec(rest);
      const href = m && safeUrl(m[2]);
      if (m && href) {
        push({ type: "link", href, children: parseInline(m[1], MAX_DEPTH) });
        i += m[0].length;
        continue;
      }
    }
    if (char === "h" && depth < MAX_DEPTH && !wordy(src[i - 1])) {
      const m = URL_TEXT.exec(rest);
      const shown = m && trimUrl(m[0]);
      const href = shown && safeUrl(shown);
      if (shown && href) {
        push({ type: "link", href, children: [{ type: "text", text: shown }] });
        i += shown.length;
        continue;
      }
    }
    if (char === "s" && depth < MAX_DEPTH && !wordy(src[i - 1])) {
      const m = INVITE.exec(rest);
      if (m) {
        const link = trimUrl(m[0]);
        push({ type: "invite", link });
        i += link.length;
        continue;
      }
    }
    if (depth < MAX_DEPTH) {
      for (const [mark, type] of marks) {
        if (!rest.startsWith(mark)) continue;
        // snake_case and 2*3*4 are not emphasis.
        if (mark.length === 1 && wordy(src[i - 1])) break;
        const open = i + mark.length;
        if (/\s/.test(src[open] ?? " ")) continue;
        const end = findClose(src, mark, open + 1);
        if (end === -1) continue;
        push({ type, children: parseInline(src.slice(open, end), depth + 1) });
        i = end + mark.length;
        continue scan;
      }
    }
    text += char;
    i++;
  }
  if (text) out.push({ type: "text", text });
  return out;
}

/** The text as it was typed, for when there is no room for more. */
export const asTyped = (src: string): Block[] => [
  { type: "plain", text: src.replace(MENTIONS, "@$1") },
];

export function parse(src: string): Block[] {
  const blocks: Block[] = [];
  const fence = /```(?:([\w+#-]{1,20})\n)?\n?([\s\S]*?)\n?```/g;
  let last = 0;
  for (const m of src.matchAll(fence)) {
    parseLines(src.slice(last, m.index), blocks);
    blocks.push({ type: "code", language: m[1] ?? "", text: m[2] });
    last = m.index + m[0].length;
  }
  parseLines(src.slice(last), blocks);
  return blocks;
}

/** The invites in some lines, each as a card. What is hidden in a spoiler stays there. */
const cardsOf = (lines: Inline[][]): Block[] =>
  lines.flat().flatMap((n) => {
    if (n.type === "invite") return [n];
    return "children" in n && n.type !== "spoiler" ? cardsOf([n.children]) : [];
  });

/** What is left of a line to read if its invites show as cards below it. */
function besideCards(line: Inline[]): Inline[] {
  const words = line.filter((n) => n.type !== "invite" && !(n.type === "text" && !n.text.trim()));
  if (!words.length) return [];
  const only = line.filter((n) => n.type === "invite").length === 1;
  return only && line.at(-1)?.type === "invite" ? line.slice(0, -1) : line;
}

function parseLines(src: string, blocks: Block[]) {
  const trimmed = src.replace(/^\n|\n$/g, "");
  if (!trimmed) return;
  const lines = trimmed.split("\n");
  let i = 0;
  while (i < lines.length) {
    const heading = /^#{1,3}\s+(.+)$/.exec(lines[i]);
    if (heading) {
      blocks.push({ type: "heading", children: parseInline(heading[1]) });
      i++;
      continue;
    }
    if (lines[i].startsWith(">")) {
      const quoted: Inline[][] = [];
      while (lines[i]?.startsWith(">")) quoted.push(parseInline(lines[i++].replace(/^>\s?/, "")));
      blocks.push({ type: "quote", lines: quoted });
      continue;
    }
    const first = ITEM.exec(lines[i]);
    if (first) {
      const ordered = first[1] !== undefined;
      const items: Inline[][] = [];
      let m: RegExpExecArray | null = first;
      while (m && (m[1] !== undefined) === ordered) {
        items.push(parseInline(m[2]));
        m = ITEM.exec(lines[++i] ?? "");
      }
      blocks.push({ type: "list", ordered, start: Number(first[1] ?? 1), items });
      blocks.push(...cardsOf(items));
      continue;
    }
    let paragraph: Inline[][] = [];
    const end = () => {
      if (paragraph.length) blocks.push({ type: "paragraph", lines: paragraph });
      paragraph = [];
    };
    do {
      const line = parseInline(lines[i++]);
      const cards = cardsOf([line]);
      const left = cards.length ? besideCards(line) : line;
      if (left.length || !cards.length) paragraph.push(left);
      if (cards.length) end();
      blocks.push(...cards);
    } while (i < lines.length && !/^(?:>|#{1,3}\s+\S)/.test(lines[i]) && !ITEM.test(lines[i]));
    end();
  }
}

const EMOJI_ONLY = /^(?:\p{Extended_Pictographic}|\p{Emoji_Component}|\s)+$/u;

/** True for a message that is just a few emotes, which is shown larger. */
export function isJumbo(blocks: Block[]): boolean {
  const [only] = blocks;
  if (blocks.length !== 1 || only.type !== "paragraph" || only.lines.length !== 1) return false;
  let count = 0;
  for (const node of only.lines[0]) {
    if (node.type === "emote") count++;
    else if (node.type !== "text") return false;
    else if (!node.text.trim()) continue;
    else if (EMOJI_ONLY.test(node.text) && !/^[\d#*\s]+$/.test(node.text)) {
      count += [...new Intl.Segmenter().segment(node.text.replace(/\s/g, ""))].length;
    } else return false;
  }
  return count > 0 && count <= 8;
}

/** One line of plain text, for quotes, notifications and search results. */
export function plain(src: string): string {
  return src
    .replace(/```(?:[\w+#-]{1,20}\n)?\n?([\s\S]*?)\n?```/g, "$1")
    .replace(INVITES, (link) => INVITE_TEXT + link.slice(trimUrl(link).length))
    .replace(/@\[([^\]\n]{1,64})\]\([A-Za-z0-9+/=_-]{8,128}\)/g, "@$1")
    .replace(/\[([^\]\n]+)\]\(https?:\/\/[^\s)]+\)/g, "$1")
    .replace(/\|\|[\s\S]+?\|\|/g, "▮▮▮")
    .replace(/\*\*|__|~~|`/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

export const mentions = (src: string, key: string) => src.includes(`](${key})`);
