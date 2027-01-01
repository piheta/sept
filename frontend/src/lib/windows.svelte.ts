import { gather, pass } from "./drafts.svelte";
import { backend } from "./services";
import type { OwnWindow, Place } from "./types";

/**
 * Which chats have windows of their own, for the main one. Go opens those, see chats.go. The
 * main window can show the same chat, so each of the two has its own text in the making.
 */
class Windows {
  #all = $state.raw<OwnWindow[]>([]);
  #opening = new Set<string>();

  async start() {
    backend.on("windows", (all) => this.#take(all));
    this.#take(await backend.chatWindows());
  }

  #take(all: OwnWindow[]) {
    this.#all = all;
    gather(all);
  }

  has(server: string, channel: string) {
    return this.#all.some((w) => w.server === server && w.channel === channel);
  }

  /** Whether someone looks at a chat in its window. */
  front(server: string, channel: string) {
    return this.#all.some((w) => w.server === server && w.channel === channel && w.front);
  }

  /**
   * Opens one, with what is being written there, or brings the one that a chat has to the front.
   * `at` is where the pointer is in ours.
   */
  async open(place: Place, title: string, at: { x: number; y: number } | null) {
    const key = `${place.server}/${place.channel}`;
    // Only once, or the second time would leave an empty text in place of the first.
    if (!this.has(place.server, place.channel) && !this.#opening.has(key)) pass(place);
    this.#opening.add(key);
    try {
      await backend.openChatWindow(place, title, at);
    } catch (err) {
      gather(this.#all);
      throw err;
    } finally {
      this.#opening.delete(key);
    }
  }
}

export const windows = new Windows();
