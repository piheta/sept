import { REWATCH_FOR } from "./media";
import type { CallStatus, Participant } from "./types";

/** What a window of its own shows. */
export interface Shown {
  /** The share's id, which changes when someone reconnects. */
  id: string;
  /** The id of whoever shares it. */
  owner: string;
  /** Whether it went away along with our connection. */
  lost: boolean;
  /** Since when our connection is back without it, or 0. */
  waiting: number;
}

/**
 * How large a window opens for a picture of this size, which can be unknown. It has the same shape,
 * and is small if it goes on top of everything else.
 */
export function opening({ width = 0, height = 0 }, onTop: boolean) {
  const shape = width && height ? width / height : 16 / 9;
  const side = onTop ? 480 : 960;
  return {
    width: Math.round(side * Math.min(1, shape)),
    height: Math.round(side / Math.max(1, shape)),
  };
}

/**
 * Brings a window in step with the call, and returns whether it stays. It closes when its
 * screen or the call ends. After a lost connection it waits for the same person's screen,
 * for as long as the call looks for that. `taken` are the screens that have a window already.
 */
export function follow(
  shown: Shown,
  call: { status: CallStatus; watching: string[]; people: Participant[] },
  taken: string[],
  now = Date.now(),
): boolean {
  if (call.watching.includes(shown.id)) {
    shown.lost = false;
    shown.waiting = 0;
    return true;
  }
  if (call.status === "reconnecting") {
    shown.lost = true;
    shown.waiting = 0;
    return true;
  }
  if (call.status !== "connected" || !shown.lost) return false;
  const back = call.people
    .filter((p) => p.key === shown.owner)
    .flatMap((p) => p.shares)
    .find((s) => s.kind === "screen" && call.watching.includes(s.id) && !taken.includes(s.id));
  if (back) {
    shown.id = back.id;
    shown.lost = false;
    shown.waiting = 0;
    return true;
  }
  shown.waiting ||= now;
  return now - shown.waiting <= REWATCH_FOR;
}
