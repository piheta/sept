import type { Server } from "./types";

/** Text channels first, otherwise in the server's own order. */
export const channelsOf = (server: Server) =>
  [...server.channels].sort((a, b) => a.kind.localeCompare(b.kind));

/** Unread messages of a private chat. Each is meant for us, like a mention. */
export const unreadOf = (chat: Server) => chat.channels.reduce((n, c) => n + c.unread, 0);

/** The other person of a private chat, as far as we know them. */
export const peerOf = (chat: Server) => chat.members.find((m) => m.key === chat.peer);

/** Members of a server: online first, then whoever made it, then by name. */
export const membersOf = (server: Server | null) =>
  [...(server?.members ?? [])].sort(
    (a, b) =>
      Number(b.online) - Number(a.online) ||
      Number(b.owner) - Number(a.owner) ||
      a.name.localeCompare(b.name),
  );
