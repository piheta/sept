import type { Attachment } from "svelte/attachments";
import type { IconName } from "./icons";
import type { Share } from "./types";

export type Anchor = Element | { x: number; y: number };

export type MenuItem =
  | { type: "action"; label: string; icon: IconName; danger?: boolean; run: () => void }
  | { type: "volume"; key: string; of: Share["kind"] }
  | { type: "profile"; key: string; name: string }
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
    node.addEventListener("pointerenter", enter);
    node.addEventListener("pointerleave", hide);
    node.addEventListener("pointerdown", hide);
    node.addEventListener("focus", focus);
    node.addEventListener("blur", hide);
    return () => {
      hide();
      node.removeEventListener("pointerenter", enter);
      node.removeEventListener("pointerleave", hide);
      node.removeEventListener("pointerdown", hide);
      node.removeEventListener("focus", focus);
      node.removeEventListener("blur", hide);
    };
  };
}
