import { own } from "../own";
import type { Backend, Events, OwnWindow, Place } from "../types";

// The demo page in the window of a chat has no data of its own. It asks the main one for
// everything, and hears what that hears.

type Ask = { id: string; method: keyof Backend; args: unknown[] };
type Answer = { id: string; value?: unknown; error?: string };
type News = { event: keyof Events; data: unknown };
type Hear = (event: keyof Events, data: unknown) => void;

const line = new BroadcastChannel("sept-demo");

/** What works without the main page: it has the same files and pictures. */
const alone = ["on", "pictureUrl", "fetchGif", "fetchFile", "nameWindow"];

/** In the main window: answers the others. */
function answer(backend: Backend) {
  line.onmessage = async ({ data }: MessageEvent<Ask>) => {
    if (!data.method) return;
    const { id, method, args } = data;
    if (method === "upload") args.push(() => {}, new AbortController().signal);
    try {
      const run = backend[method] as (...args: unknown[]) => unknown;
      line.postMessage({ id, value: await run(...args) } satisfies Answer);
    } catch (err) {
      line.postMessage({ id, error: (err as Error).message } satisfies Answer);
    }
  };
  return backend;
}

/** In the window of a chat. */
function ask(backend: Backend, hear: Hear): Backend {
  const open = new Map<string, (answer: Answer) => void>();
  line.onmessage = ({ data }: MessageEvent<Answer | News>) => {
    if ("event" in data) hear(data.event, data.data);
    else open.get(data.id)?.(data);
  };
  const remote = (method: keyof Backend) =>
    function (...args: unknown[]) {
      return new Promise((resolve, reject) => {
        const id = crypto.randomUUID();
        open.set(id, ({ value, error }) => {
          open.delete(id);
          if (error) reject(new Error(error));
          else resolve(value);
        });
        const plain = args.filter((a) => typeof a !== "function" && !(a instanceof AbortSignal));
        line.postMessage({ id, method, args: plain } satisfies Ask);
      });
    };
  const names = Object.keys(backend) as (keyof Backend)[];
  return Object.fromEntries(
    names.map((name) => [name, alone.includes(name) ? backend[name] : remote(name)]),
  ) as unknown as Backend;
}

export const share = (backend: Backend, hear: Hear) => (own ? ask(backend, hear) : answer(backend));

/** Tells the other windows what happened. */
export function pass(event: keyof Events, data: unknown) {
  if (!own) line.postMessage({ event, data } satisfies News);
}

/** The windows of chats, as Go has them. */
export class ChatWindows {
  #all: { place: Place; window: Window; holds: boolean; front: boolean }[] = [];

  constructor(private emit: <K extends keyof Events>(event: K, data: Events[K]) => void) {
    setInterval(() => this.#look(), 200);
  }

  #find({ server, channel }: Place) {
    return this.#all.find((w) => w.place.server === server && w.place.channel === channel);
  }

  #look() {
    if (!this.#all.some((w) => w.window.closed)) return;
    this.#all = this.#all.filter((w) => !w.window.closed);
    this.emit("windows", this.places);
  }

  get places(): OwnWindow[] {
    return this.#all.map((w) => ({ ...w.place, front: w.front }));
  }

  open(place: Place, at: { x: number; y: number } | null) {
    const known = this.#find(place);
    if (known) return known.window.focus();
    const { x, y } = at ?? { x: 60, y: 60 };
    const where = `left=${screenX + x},top=${screenY + y},width=480,height=600`;
    const page = `?${new URLSearchParams({ mock: "", ...place })}`;
    const window = globalThis.open(page, "", `popup,${where}`);
    if (!window) throw new Error("the browser didn't allow it");
    this.#all = [...this.#all, { place, window, holds: false, front: false }];
    this.emit("windows", this.places);
  }

  close(place: Place) {
    const found = this.#find(place);
    if (found?.holds) this.emit("leaving", place);
    else found?.window.close();
  }

  hold(place: Place, on: boolean) {
    const found = this.#find(place);
    if (found) found.holds = on;
  }

  look(place: Place, on: boolean) {
    const found = this.#find(place);
    if (!found || found.front === on) return;
    found.front = on;
    this.emit("windows", this.places);
  }
}
