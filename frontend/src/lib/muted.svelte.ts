import { load, onsaved, save } from "./storage";
import type { Channel, Server } from "./types";

/** Servers, private chats and channels that stay quiet. Nobody else knows, and it stays on this device. */
let ids = $state.raw<string[]>(load("muted", []));
onsaved<string[]>("muted", (now) => (ids = now));

const idOf = (server: string, channel: string) => (channel ? `${server}/${channel}` : server);

/** A channel is also muted when its server is. */
export const isMuted = (server: string, channel = "") =>
  ids.includes(server) || ids.includes(idOf(server, channel));

export function setMuted(muted: boolean, server: string, channel = "") {
  const id = idOf(server, channel);
  ids = ids.filter((i) => i !== id);
  if (muted) ids = [...ids, id];
  save("muted", ids);
}

/** Unread messages that deserve a mark. In a muted channel only mentions do. */
export const unreadIn = (server: Server, channel: Channel) =>
  isMuted(server.id, channel.id) ? channel.mentions : channel.unread;

/**
 * The number on Sept's icon: every message that deserves a mark. A message request counts
 * even while what they wrote waits for our answer.
 */
export const unreadEverywhere = (servers: Server[]) =>
  servers
    .map((s) => s.channels.reduce((n, c) => n + unreadIn(s, c), 0) || Number(s.request))
    .reduce((a, b) => a + b, 0);
