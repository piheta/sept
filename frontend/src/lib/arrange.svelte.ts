import { tick } from "svelte";
import { app } from "./app.svelte";
import { channelsOf } from "./lists";
import { setServerOrder } from "./order.svelte";
import { markDropped, SLOP } from "./press";
import { backend } from "./services";
import { canSplit, carry, dragPlace, type Look } from "./split.svelte";
import type { Channel, Server, State } from "./types";

/** Near this many pixels from the edge of the sidebar, it scrolls. */
const EDGE = 32;
/** How long rows take to slide into place. Reduced motion shortens it in app.css. */
const MS = 180;
const EASE = "cubic-bezier(0.2, 0, 0, 1)";

/**
 * The order just chosen. It's shown until the app has it: while the app is still
 * writing it (`until` undefined), and then until the app's state changes.
 */
let chosen = $state.raw<{ server: string; ids: string[]; until?: State | null } | null>(null);

/** A server's channels as the sidebar lists them, text before voice. */
export function arranged(server: Server): Channel[] {
  const list = channelsOf(server);
  if (chosen?.server !== server.id) return list;
  if (chosen.until !== undefined && chosen.until !== app.snapshot) return list;
  const { ids } = chosen;
  const place = (c: Channel) => {
    const at = ids.indexOf(c.id);
    return at < 0 ? ids.length : at;
  };
  return list.sort((a, b) => a.kind.localeCompare(b.kind) || place(a) - place(b));
}

const orderOf = (server: Server) => arranged(server).map((c) => c.id);

/** Shows a new order at once, and has the app write it for everyone. */
function choose(server: Server, ids: string[]) {
  const mine = { server: server.id, ids };
  chosen = mine;
  void backend.arrangeChannels(server.id, ids).then(
    () => {
      if (chosen === mine) chosen = { ...mine, until: app.snapshot };
    },
    (err: unknown) => {
      void slide(channelRows(server.id), () => {
        if (chosen === mine) chosen = null;
      });
      void app.attempt("Couldn't move the channel", () => Promise.reject(err));
    },
  );
}

/** The rows of one server's channels, in each list that shows them. */
const channelRows = (server: string) => () =>
  [...document.querySelectorAll(`[data-channels="${CSS.escape(server)}"]`)].flatMap((list) => [
    ...list.querySelectorAll<HTMLElement>(":scope > li[data-channel]"),
  ]);

/** The servers in the sidebar, each with its channels. */
const serverRows = () => [
  ...document.querySelectorAll<HTMLElement>("[data-servers] > [data-server]"),
];

function place(row: HTMLElement, y: number, animate: boolean) {
  row.style.transition = animate ? `transform ${MS}ms ${EASE}` : "none";
  row.style.transform = y ? `translateY(${y}px)` : "";
}

function settle(rows: HTMLElement[]) {
  for (const row of rows) {
    row.style.transition = row.style.transform = "";
    delete row.dataset.lifted;
  }
}

const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

/** Makes a change to the order, and slides each row from where it was to where it is now. */
async function slide(rowsNow: () => HTMLElement[], change: () => void) {
  const before = new Map(rowsNow().map((r) => [r, r.getBoundingClientRect().top]));
  change();
  await tick();
  const moved: HTMLElement[] = [];
  for (const row of rowsNow()) {
    const was = before.get(row);
    if (was === undefined) continue;
    const by = was - row.getBoundingClientRect().top;
    if (Math.abs(by) < 0.5) continue;
    place(row, by, false);
    moved.push(row);
  }
  if (!moved.length) return;
  void document.body.offsetHeight; // so that the slide starts from there
  for (const row of moved) place(row, 0, true);
  await wait(MS);
  for (const row of moved) if (!row.style.transform) row.style.transition = "";
}

/** Moves a channel one place up or down among those of its kind. */
export function moveChannel(server: Server, channel: Channel, by: -1 | 1) {
  const ids = orderOf(server);
  const from = ids.indexOf(channel.id);
  [ids[from], ids[from + by]] = [ids[from + by], ids[from]];
  void slide(channelRows(server.id), () => choose(server, ids));
}

/** Whether a channel can move one place up or down among those of its kind. */
export function canMove(server: Server, channel: Channel, by: -1 | 1) {
  const list = arranged(server);
  return list[list.findIndex((c) => c.id === channel.id) + by]?.kind === channel.kind;
}

/** Moves a server one place up or down in this person's sidebar. */
export function moveServer(server: Server, by: -1 | 1) {
  const ids = app.servers.map((s) => s.id);
  const from = ids.indexOf(server.id);
  if (!canMoveServer(server, by)) return;
  [ids[from], ids[from + by]] = [ids[from + by], ids[from]];
  void slide(serverRows, () => setServerOrder(ids));
}

/** Whether a server can move one place up or down in the sidebar. */
export function canMoveServer(server: Server, by: -1 | 1) {
  const at = app.servers.findIndex((s) => s.id === server.id);
  return at >= 0 && !!app.servers[at + by];
}

/** Moves `id` to just before or after `other` in `ids`. */
function moveNextTo(ids: string[], id: string, other: string, after: boolean) {
  ids.splice(ids.indexOf(id), 1);
  ids.splice(ids.indexOf(other) + (after ? 1 : 0), 0, id);
  return ids;
}

let busy = false;

type Pointer = { pointerId: number; clientX: number; clientY: number };

/** What sets one list apart from another for `reorder`. */
type List = {
  /** Its rows, in order. */
  rows: () => HTMLElement[];
  /** The first and last of the rows that the one at `from` can move among. */
  span: (rows: HTMLElement[], from: number) => [number, number] | null;
  /** Takes a press that goes sideways, or a row that can't move. Without it, the row moves anyway. */
  aside?: (at: Pointer) => void;
  /** Whether the pointer has gone far enough out of the sidebar to hand the row to `aside`. */
  away?: (x: number) => boolean;
  /** Puts the row before or after another, once it has slid there. */
  drop: (other: HTMLElement, after: boolean) => void;
};

/**
 * Lets a row be moved up or down its list: the row follows the pointer, and the rows
 * it passes slide out of its way. A press that doesn't move is an ordinary click.
 */
function reorder(e: PointerEvent, handle: HTMLElement, row: HTMLElement, list: List) {
  const scroller = row.closest("nav");
  const startX = e.clientX;
  const startY = e.clientY;
  const startScroll = scroller?.scrollTop ?? 0;
  let pointerX = startX;
  let pointerY = startY;
  let frame = 0;

  // Filled in once the press becomes a drag.
  let rows: HTMLElement[] = [];
  let tops: number[] = [];
  let bottoms: number[] = [];
  let from = -1;
  let first = 0;
  let last = 0;
  let to = -1;
  let size = 0;
  let lowest = 0;
  let highest = 0;

  function begin() {
    rows = list.rows();
    from = rows.indexOf(row);
    const span = from < 0 ? null : list.span(rows, from);
    if (!span || span[0] === span[1]) return false;
    [first, last] = span;
    const boxes = rows.map((r) => r.getBoundingClientRect());
    tops = boxes.map((b) => b.top);
    bottoms = boxes.map((b) => b.bottom);
    const gap = rows.length > 1 ? Math.max(0, tops[1] - bottoms[0]) : 0;
    size = bottoms[from] - tops[from] + gap;
    lowest = tops[first] - tops[from];
    highest = bottoms[last] - bottoms[from];
    to = from;
    handle.setPointerCapture(e.pointerId);
    document.documentElement.style.cursor = "grabbing";
    document.documentElement.style.userSelect = "none";
    row.dataset.lifted = "";
    row.style.transition = "background-color 150ms, box-shadow 150ms"; // and the row follows the pointer exactly
    for (let i = first; i <= last; i++) if (i !== from) place(rows[i], 0, true);
    return true;
  }

  function follow() {
    if (list.away?.(pointerX)) return handOff();
    if (scroller) {
      const box = scroller.getBoundingClientRect();
      if (pointerY < box.top + EDGE) scroller.scrollTop -= 6;
      else if (pointerY > box.bottom - EDGE) scroller.scrollTop += 6;
    }
    update();
    frame = requestAnimationFrame(follow);
  }

  /** Puts the row under the pointer, and the rows it passed out of its way. */
  function update() {
    const scrolled = (scroller?.scrollTop ?? 0) - startScroll;
    const y = Math.min(Math.max(pointerY - startY + scrolled, lowest), highest);
    row.style.transform = `translateY(${y}px)`;
    // It takes a row's place once its middle passes that row's middle.
    const middle = (tops[from] + bottoms[from]) / 2 + y;
    let next = from;
    for (let i = first; i <= last; i++) {
      const theirs = (tops[i] + bottoms[i]) / 2;
      if (i < from && middle <= theirs) next = Math.min(next, i);
      if (i > from && middle >= theirs) next = Math.max(next, i);
    }
    if (next !== to) {
      to = next;
      for (let i = first; i <= last; i++) {
        if (i === from) continue;
        const shift = i > from && i <= to ? -size : i < from && i >= to ? size : 0;
        rows[i].style.transform = shift ? `translateY(${shift}px)` : "";
      }
    }
  }

  /** Out of the sidebar, the row goes back in line and is handed to `aside`. */
  function handOff() {
    stop();
    busy = true;
    for (let i = first; i <= last; i++) place(rows[i], 0, true);
    setTimeout(() => {
      settle(rows);
      busy = false;
    }, MS);
    list.aside?.({ pointerId: e.pointerId, clientX: pointerX, clientY: pointerY });
  }

  function onmove(m: PointerEvent) {
    if (m.pointerId !== e.pointerId) return;
    pointerX = m.clientX;
    pointerY = m.clientY;
    if (frame) return;
    const dx = Math.abs(pointerX - startX);
    const dy = Math.abs(pointerY - startY);
    if (Math.max(dx, dy) < SLOP) return;
    // Clearly sideways, or with nothing to move past, it is handed on at once.
    if ((list.aside && dx > 2 * dy) || !begin()) {
      stop();
      list.aside?.(m);
      return;
    }
    frame = requestAnimationFrame(follow);
  }

  function stop() {
    removeEventListener("pointermove", onmove);
    removeEventListener("pointerup", onup);
    removeEventListener("pointercancel", oncancel);
    removeEventListener("keydown", onkey, true);
    cancelAnimationFrame(frame);
    document.documentElement.style.cursor = "";
    document.documentElement.style.userSelect = "";
  }

  async function finish(keep: boolean) {
    const dragged = frame !== 0;
    stop();
    if (!dragged) return;
    if (keep) update(); // where it was let go, even between frames
    busy = true;
    markDropped();
    const moves = keep && to !== from;
    const end = !moves ? 0 : to > from ? bottoms[to] - bottoms[from] : tops[to] - tops[from];
    place(row, end, true);
    if (!moves) for (let i = first; i <= last; i++) place(rows[i], 0, true);
    await wait(MS);
    if (moves) {
      list.drop(rows[to], to > from);
      await tick(); // the rows are in their new order, so their places are where they are
    }
    settle(rows);
    busy = false;
  }

  const onup = (u: PointerEvent) => u.pointerId === e.pointerId && void finish(true);
  const oncancel = () => void finish(false);
  function onkey(k: KeyboardEvent) {
    if (k.key !== "Escape") return;
    k.stopPropagation();
    void finish(false);
  }
  addEventListener("pointermove", onmove);
  addEventListener("pointerup", onup);
  addEventListener("pointercancel", oncancel);
  addEventListener("keydown", onkey, true);
}

/**
 * Lets a channel be dragged. Sideways, or out of the sidebar, it is carried to
 * the main area to show next to what is open. Otherwise the owner moves it up
 * or down among the channels of its kind.
 */
export function dragChannel(
  e: PointerEvent,
  server: Server,
  channel: Channel,
  reorderable: boolean,
) {
  if (e.button !== 0 || busy) return;
  const spot = { server: server.id, channel: channel.id };
  const look: Look = { name: channel.name, icon: channel.kind === "text" ? "hash" : "volume" };
  if (!reorderable || !server.owner) return dragPlace(e, spot, look);
  const handle = e.currentTarget as HTMLElement;
  const row = handle.closest<HTMLElement>("li[data-channel]");
  const list = row?.parentElement;
  if (!row || !list) return;
  const sidebar = list.closest("nav");
  reorder(e, handle, row, {
    rows: () => [...list.querySelectorAll<HTMLElement>(":scope > li[data-channel]")],
    span(rows) {
      const kinds = rows.map((r) => server.channels.find((c) => c.id === r.dataset.channel)?.kind);
      if (kinds.some((k) => !k)) return null;
      return [kinds.indexOf(channel.kind), kinds.lastIndexOf(channel.kind)];
    },
    aside: (at) => carry(at, handle, spot, look),
    away: (x) => !!sidebar && canSplit() && x > sidebar.getBoundingClientRect().right + EDGE,
    drop(other, after) {
      choose(server, moveNextTo(orderOf(server), channel.id, other.dataset.channel!, after));
    },
  });
}

/** Lets a server be dragged up or down the sidebar, by its name. Only this device keeps the order. */
export function dragServer(e: PointerEvent, server: Server) {
  if (e.button !== 0 || busy) return;
  const handle = e.currentTarget as HTMLElement;
  const row = handle.closest<HTMLElement>("[data-server]");
  if (!row) return;
  reorder(e, handle, row, {
    rows: serverRows,
    span: (rows) => [0, rows.length - 1],
    drop(other, after) {
      const ids = app.servers.map((s) => s.id);
      setServerOrder(moveNextTo(ids, server.id, other.dataset.server!, after));
    },
  });
}
