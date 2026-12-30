import type { Participant } from "./types";

/** How long someone's connection may take to recover before their screen counts as new. */
const RECOVERY = 45_000;

interface Screen {
  key: string;
  /** Which of their connections it is on, see `connection`. */
  on: string;
  /** Since when it's missing along with its connection, or 0. */
  gone: number;
}

/** The screens that someone shares. */
export const screensOf = ({ shares }: Participant) => shares.filter((s) => s.kind === "screen");

/** Everyone's microphone is published once per connection, and keeps its id for as long. */
const connection = ({ shares, session }: Participant) =>
  shares.find((s) => s.kind === "mic")?.id ?? session;

/** Notices when someone in our call starts to share a screen. */
export class LiveScreens {
  #call = "";
  #known = new Map<string, Screen>();

  /**
   * Takes who else is in the call, each time that changes. Returns whether someone
   * went live: not for what was there when we came, nor for what comes back after
   * a lost connection, theirs or ours.
   */
  started(call: string, others: Participant[], connected: boolean, now = Date.now()): boolean {
    const joined = call !== this.#call;
    if (joined) this.#known.clear();
    this.#call = call;

    const connections = new Set(others.map(connection));
    const screens = new Map<string, Screen>();
    for (const person of others)
      for (const { id, kind } of person.shares)
        if (kind === "screen")
          screens.set(id, { key: person.key, on: connection(person), gone: 0 });

    for (const [id, screen] of this.#known) {
      if (screens.has(id)) continue;
      const stopped = !screen.gone && connections.has(screen.on);
      const late = connected && screen.gone && now - screen.gone > RECOVERY;
      if (stopped || late) this.#known.delete(id);
      // While we are away ourselves, we can't tell who is.
      else if (!screen.gone || !connected) screen.gone = now;
    }

    const returned = ({ key, on }: Screen) =>
      [...this.#known.values()].some((known) => known.key === key && known.on !== on);
    const fresh = [...screens].some(([id, s]) => !this.#known.has(id) && !returned(s));
    for (const [id, screen] of screens) this.#known.set(id, screen);
    return fresh && connected && !joined;
  }
}
