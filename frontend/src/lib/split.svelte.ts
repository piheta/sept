import { app, type Pane, type Where } from "./app.svelte";
import { own } from "./own";
import { markDropped, SLOP } from "./press";
import { load, save } from "./storage";

/** The space between two panes, which is also the handle that resizes them. */
export const GAP = 8;
/** The narrowest a pane gets. */
export const MIN = 280;
/** How long panes take to slide in, out and past each other. Reduced motion shortens it in app.css. */
export const MS = 260;
/** Close to `cubicOut` from svelte/easing, for CSS. */
export const EASE = "cubic-bezier(0.33, 1, 0.68, 1)";
/** How far each pane can be resized, as a share of the width. */
export const RATIOS = [0.3, 0.7] as const;

/** Something that can be dragged out of the sidebar: a channel, or someone to write to. */
export type Place = { server: string; channel: string } | { person: string };

/** What the dragged thing looks like. */
export type Look = { name: string; icon?: "hash" | "volume"; person?: string };

/** Where a drop goes: next to the one pane, in place of one of two, or into a window of its own. */
export type Target = { side: "left" | "right" } | { pane: Pane } | { window: true };

class Split {
  /** What is being dragged out of the sidebar, and where the pointer is. */
  drag = $state.raw<{ place: Place; look: Look } | null>(null);
  x = $state(0);
  y = $state(0);
  /** Where it would go if dropped now. Stays while a dropped chat is being opened. */
  target = $state.raw<Target | null>(null);
  look = $state.raw<Look | null>(null);
  /** True while a drop turns the preview into a pane, which is then already in place. */
  landing = $state(false);
  /** The left pane's share of the width. */
  ratio = $state(load("split-ratio", 0.5));

  resize(ratio: number, done: boolean) {
    this.ratio = Math.min(Math.max(ratio, RATIOS[0]), RATIOS[1]);
    if (done) save("split-ratio", this.ratio);
  }
}

export const split = new Split();

/** Whether something could be shown next to what is open now. */
export const canSplit = () => !own && app.tab !== "settings" && app.roomForTwo && !!app.pane.server;

/** Whether something can have a window of its own, which chats and text channels can. */
export function canLeave(place: Place) {
  if (own) return false;
  if ("person" in place) return true;
  const channel = app.find(place.server)?.channels.find((c) => c.id === place.channel);
  return channel?.kind === "text";
}

/** How far outside of our window something has to be dropped. Closer to it may be a slip. */
const OUT = 12;

/** Whether a point is outside of our window. */
export const outside = (x: number, y: number) =>
  x < -OUT || y < -OUT || x > innerWidth + OUT || y > innerHeight + OUT;

/** Whether a pane on screen shows the place already. */
export const isShown = (place: Place) =>
  app.shown.some((p) =>
    "person" in place ? p.server?.peer === place.person : p.shows(place.server, place.channel),
  );

const same = (a: Target | null, b: Target | null) =>
  a === b ||
  (!!a &&
    !!b &&
    ("side" in a
      ? "side" in b && a.side === b.side
      : "pane" in a
        ? "pane" in b && a.pane === b.pane
        : "window" in b));

/** Works out where a drop at the pointer would go. */
function aim(place: Place) {
  const area = document.querySelector("[data-panes]")?.getBoundingClientRect();
  const { x, y } = split;
  let next: Target | null = null;
  const over = area && x >= area.left && x <= area.right && y >= area.top && y <= area.bottom;
  if (outside(x, y)) {
    if (canLeave(place)) next = { window: true };
  } else if (area && over && canSplit() && !isShown(place)) {
    const middle = area.left + area.width / 2;
    if (app.shown.length < 2) next = { side: x < middle ? "left" : "right" };
    else {
      const right = document.querySelector(`[data-pane="${app.shown[1].id}"]`);
      next = { pane: app.shown[x < (right?.getBoundingClientRect().left ?? middle) ? 0 : 1] };
    }
  }
  if (!same(next, split.target)) split.target = next;
}

/** Opens the dropped place where it was dropped. */
async function land(place: Place, target: Target) {
  if ("window" in target) {
    split.target = null;
    return app.openWindow(place, { x: Math.round(split.x), y: Math.round(split.y) });
  }
  const where: Where = "pane" in target ? target.pane : target.side;
  split.landing = true;
  if ("person" in place) await app.placeChat(place.person, where);
  else app.place(place.server, place.channel, where);
  split.target = null;
  // Long enough for the new pane to start out where the preview was.
  setTimeout(() => (split.landing = false), 50);
}

type At = { pointerId: number; clientX: number; clientY: number };

/**
 * Carries a place from the sidebar over the main area, where it shows where it
 * would go. Dropped there, the view splits. Dropped outside of our window, a chat gets
 * one of its own. Escape or a drop elsewhere cancel.
 */
export function carry(at: At, handle: HTMLElement, place: Place, look: Look) {
  if (!canSplit() && !canLeave(place)) return;
  const id = at.pointerId;
  const root = document.documentElement.style;
  split.drag = { place, look };
  split.look = look;
  split.x = at.clientX;
  split.y = at.clientY;
  aim(place);
  if (!handle.hasPointerCapture(id)) handle.setPointerCapture(id);
  root.cursor = "grabbing";
  root.userSelect = "none";

  function onmove(m: PointerEvent) {
    if (m.pointerId !== id) return;
    split.x = m.clientX;
    split.y = m.clientY;
    aim(place);
  }

  function end(keep: boolean) {
    removeEventListener("pointermove", onmove);
    removeEventListener("pointerup", onup);
    removeEventListener("pointercancel", oncancel);
    removeEventListener("keydown", onkey, true);
    root.cursor = root.userSelect = "";
    markDropped();
    const target = keep ? split.target : null;
    split.drag = null;
    if (target) void land(place, target);
    else split.target = null;
  }

  const onup = (u: PointerEvent) => u.pointerId === id && end(true);
  const oncancel = (c: PointerEvent) => c.pointerId === id && end(false);
  function onkey(k: KeyboardEvent) {
    if (k.key !== "Escape") return;
    k.preventDefault();
    k.stopPropagation();
    end(false);
    addEventListener("pointerup", markDropped, { once: true }); // which is no click, either
  }
  addEventListener("pointermove", onmove);
  addEventListener("pointerup", onup);
  addEventListener("pointercancel", oncancel);
  addEventListener("keydown", onkey, true);
}

/** Lets a row of the sidebar be dragged out of it. A press that doesn't move is a click. */
export function dragPlace(e: PointerEvent, place: Place, look: Look) {
  if (e.button !== 0 || (!canSplit() && !canLeave(place))) return;
  const handle = e.currentTarget as HTMLElement;
  const { pointerId, clientX, clientY } = e;

  function onmove(m: PointerEvent) {
    if (m.pointerId !== pointerId) return;
    if (Math.hypot(m.clientX - clientX, m.clientY - clientY) < SLOP) return;
    stop();
    carry(m, handle, place, look);
  }

  function stop() {
    removeEventListener("pointermove", onmove);
    removeEventListener("pointerup", stop);
    removeEventListener("pointercancel", stop);
  }
  addEventListener("pointermove", onmove);
  addEventListener("pointerup", stop);
  addEventListener("pointercancel", stop);
}
