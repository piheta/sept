import type { Server } from "./types";

/** Text channels first, otherwise in the server's own order. */
export const channelsOf = (server: Server) =>
  [...server.channels].sort((a, b) => a.kind.localeCompare(b.kind));

/** Members of a server: online first, then whoever made it, then by name. */
export const membersOf = (server: Server | null) =>
  [...(server?.members ?? [])].sort(
    (a, b) =>
      Number(b.online) - Number(a.online) ||
      Number(b.owner) - Number(a.owner) ||
      a.name.localeCompare(b.name),
  );
