import { inOrder } from "./lists";
import { load, save } from "./storage";
import type { Server } from "./types";

/** The order of servers in the sidebar. Each person picks their own, and it stays on this device. */
let ids = $state.raw<string[]>(load("server-order", []));

export const serversInOrder = (servers: Server[]) => inOrder(servers, ids);

export function setServerOrder(next: string[]) {
  ids = next;
  save("server-order", next);
}
