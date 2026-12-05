import { backend } from "./services";

/** How long to wait before asking again for a GIF that nobody could give us. */
const RETRY = 30_000;

const asked = new Map<string, number>();
/** Addresses by id, once they are here. */
export const gifs = $state<Record<string, string>>({});

/** Gets a GIF, once for all places that show it. */
export async function loadGif(id: string) {
  if (gifs[id] || Date.now() - (asked.get(id) ?? -Infinity) < RETRY) return;
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  asked.set(id, Date.now());
  try {
    gifs[id] = await backend.fetchGif(id);
  } catch {
    // There is a still picture to show instead.
  }
}
