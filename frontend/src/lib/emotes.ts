import { allEmoji } from "./emoji";
import { load, save } from "./storage";

const files = import.meta.glob<string>("../assets/emotes/*.{svg,webp}", {
  eager: true,
  query: "?url",
  import: "default",
});

/** Emote name → image address. Messages carry the name, never the address. */
export const emotes: ReadonlyMap<string, string> = new Map(
  Object.entries(files)
    .map(([path, url]): [string, string] => [
      path
        .split("/")
        .pop()!
        .replace(/\.\w+$/, ""),
      url,
    ])
    .sort(([a], [b]) => a.localeCompare(b, undefined, { sensitivity: "base" })),
);

export interface Pick {
  /** What goes into a reaction: an emote name or a unicode character. */
  value: string;
  name: string;
  url?: string;
}

const catalogue: Pick[] = [
  ...[...emotes].map(([name, url]) => ({ value: name, name, url })),
  ...allEmoji.map((e) => ({ value: e.char, name: e.name })),
];

export function describe(value: string): Pick {
  const url = emotes.get(value);
  if (url) return { value, name: value, url };
  return { value, name: allEmoji.find((e) => e.char === value)?.name ?? value };
}

/** What to type for a pick: emotes by name, emoji as themselves. */
export const asText = (pick: Pick) => (pick.url ? `:${pick.value}:` : pick.value);

export function findPicks(query: string, limit = Infinity): Pick[] {
  const q = query.toLowerCase();
  const starts: Pick[] = [];
  const contains: Pick[] = [];
  for (const pick of catalogue) {
    const name = pick.name.toLowerCase();
    if (name.split(" ").some((word) => word.startsWith(q))) starts.push(pick);
    else if (name.includes(q)) contains.push(pick);
  }
  return [...starts, ...contains].slice(0, limit);
}

const starters = ["👍", "❤️", "😂", "KEKW", "👀", "🎉", "🔥", "YEP"];

export function recentPicks(limit: number): Pick[] {
  const used = load<string[]>("recent-emotes", []);
  return [...new Set([...used, ...starters])]
    .filter((v) => emotes.has(v) || allEmoji.some((e) => e.char === v))
    .slice(0, limit)
    .map(describe);
}

export function rememberPick(value: string) {
  const rest = load<string[]>("recent-emotes", []).filter((v) => v !== value);
  save("recent-emotes", [value, ...rest].slice(0, 24));
}
