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
