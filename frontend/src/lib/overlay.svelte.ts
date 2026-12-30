import type { Attachment } from "svelte/attachments";
import { on } from "svelte/events";
import type { IconName } from "./icons";
import type { Role, Share } from "./types";

export type Anchor = Element | { x: number; y: number };

export type MenuItem =
  | { type: "action"; label: string; icon: IconName; danger?: boolean; run: () => void }
  | { type: "volume"; key: string; of: Share["kind"] }
  | { type: "profile"; key: string; name: string; roles: Role[] }
  /** Someone has it or not. A click changes that, and leaves the menu open. */
  | { type: "role"; role: Role; has: () => boolean; run: () => void }
  | { type: "note"; text: string }
  | { type: "line" };

export const overlay = $state<{
  tip: { text: string; keys: string; anchor: Element } | null;
  menu: { anchor: Anchor; label: string; items: MenuItem[]; keys: boolean } | null;
  /** How many dialogs are open, on top of each other. */
  dialogs: number;
}>({ tip: null, menu: null, dialogs: 0 });

export const action = (
  label: string,
  icon: IconName,
  run: () => void,
  danger = false,
): MenuItem => ({ type: "action", label, icon, run, danger });

export function openMenu(event: MouseEvent, label: string, items: MenuItem[], below = false) {
  event.preventDefault();
  event.stopPropagation();
  if (event.type === "click" && justClosed()) return;
  const target = event.currentTarget as Element;
  // Menus opened from the keyboard have no pointer position.
  const anchor =
    below || (!event.clientX && !event.clientY) ? target : { x: event.clientX, y: event.clientY };
  const keys = target.matches(":focus-visible, :has(:focus-visible)");
  overlay.tip = null;
  overlay.menu = { anchor, label, items, keys };
}

let closedAt = -Infinity;
export const noteClosed = () => (closedAt = performance.now());
/** The click that dismisses a popover also lands on its opener; ignore that one. */
export const justClosed = () => performance.now() - closedAt < 150;

export function tip(text: string, keys = ""): Attachment<HTMLElement> {
  return (node) => {
    if (!text) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const show = (delay: number) => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        overlay.tip = { text, keys, anchor: node };
      }, delay);
    };
    const hide = () => {
      clearTimeout(timer);
      if (overlay.tip?.anchor === node) overlay.tip = null;
    };
    const enter = (e: PointerEvent) => e.pointerType === "mouse" && show(350);
    const focus = () => node.matches(":focus-visible") && show(0);
    // Svelte may be taking the node away when that loses the focus. With `on`, it can still hide.
    const off = [
      on(node, "pointerenter", enter),
      on(node, "pointerleave", hide),
      on(node, "pointerdown", hide),
      on(node, "focus", focus),
      on(node, "blur", hide),
    ];
    return () => {
      hide();
      for (const stop of off) stop();
    };
  };
}
