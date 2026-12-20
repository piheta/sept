import type { Server } from "./types";

/** Text channels first, otherwise in the server's own order. */
export const channelsOf = (server: Server) =>
  [...server.channels].sort((a, b) => a.kind.localeCompare(b.kind));

/** Unread messages of a private chat. Each is meant for us, like a mention. */
export const unreadOf = (chat: Server) => chat.channels.reduce((n, c) => n + c.unread, 0);
