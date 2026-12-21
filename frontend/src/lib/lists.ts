import type { Server } from "./types";

/** Text channels first, otherwise in the server's own order. */
export const channelsOf = (server: Server) =>
  [...server.channels].sort((a, b) => a.kind.localeCompare(b.kind));

/** Unread messages of a private chat. Each is meant for us, like a mention. */
export const unreadOf = (chat: Server) => chat.channels.reduce((n, c) => n + c.unread, 0);

/**
 * Puts a list in the order of `ids`. What `ids` doesn't name, such as a server just
 * joined, comes after the rest, in its own order.
 */
export function inOrder<T extends { id: string }>(list: T[], ids: string[]): T[] {
  const at = new Map(ids.map((id, i) => [id, i]));
  return list
    .map((item, i) => ({ item, key: at.get(item.id) ?? ids.length + i }))
    .sort((a, b) => a.key - b.key)
    .map(({ item }) => item);
}
