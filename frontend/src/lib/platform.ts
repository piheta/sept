import { mocked } from "./mocked";

export const isMac = /Mac/.test(navigator.userAgent);
export const isWindows = /Windows/.test(navigator.userAgent);

/** "mod+shift+m" → "⌘⇧M" on a Mac, "Ctrl+Shift+M" elsewhere. */
export function keyLabel(combo: string): string {
  const names: Record<string, [string, string]> = {
    mod: ["⌘", "Ctrl"],
    shift: ["⇧", "Shift"],
    alt: ["⌥", "Alt"],
    up: ["↑", "↑"],
    down: ["↓", "↓"],
    enter: ["↩", "Enter"],
    esc: ["Esc", "Esc"],
  };
  const parts = combo.split("+").map((p) => names[p]?.[isMac ? 0 : 1] ?? p.toUpperCase());
  return parts.join(isMac ? "" : "+");
}

export function matches(e: KeyboardEvent, combo: string): boolean {
  const parts = combo.split("+");
  const aliases: Record<string, string> = { arrowup: "up", arrowdown: "down", escape: "esc" };
  const pressed = aliases[e.key.toLowerCase()] ?? e.key.toLowerCase();
  const mod = isMac ? e.metaKey : e.ctrlKey;
  const other = isMac ? e.ctrlKey : e.metaKey;
  return (
    pressed === parts.at(-1) &&
    mod === parts.includes("mod") &&
    !other &&
    e.shiftKey === parts.includes("shift") &&
    e.altKey === parts.includes("alt")
  );
}

export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
  } catch (err) {
    if (mocked) throw err;
    const { Clipboard } = await import("@wailsio/runtime");
    await Clipboard.SetText(text);
  }
}

/** Message links come from other people, so only web addresses ever leave the app. */
export function safeUrl(raw: string): string | null {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" || url.protocol === "http:" ? url.href : null;
  } catch {
    return null;
  }
}

export async function openLink(raw: string): Promise<void> {
  const url = safeUrl(raw);
  if (!url) return;
  if (mocked) {
    window.open(url, "_blank", "noopener,noreferrer");
    return;
  }
  const { Browser } = await import("@wailsio/runtime");
  await Browser.OpenURL(url);
}
