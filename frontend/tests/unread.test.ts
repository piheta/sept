import { expect, test } from "bun:test";
import type { Server } from "../src/lib/types";

// Svelte's compiler isn't here to replace this.
Object.assign(globalThis, { $state: { raw: <T>(value: T) => value } });
const { setMuted, unreadEverywhere } = await import("../src/lib/muted.svelte");

const server = (id: string, counts: [unread: number, mentions: number][], request = false) =>
  ({
    id,
    request,
    channels: counts.map(([unread, mentions], i) => ({ id: `${id}${i}`, unread, mentions })),
  }) as unknown as Server;

test("the icon counts every unread message", () => {
  expect(unreadEverywhere([])).toBe(0);
  expect(unreadEverywhere([server("a", [[3, 1], [0, 0], [2, 0]]), server("b", [[4, 0]])])).toBe(9); // prettier-ignore
});

test("in what is muted, only mentions count", () => {
  const all = [server("a", [[3, 1], [2, 0]]), server("b", [[4, 0]])]; // prettier-ignore
  setMuted(true, "a", "a0");
  expect(unreadEverywhere(all)).toBe(7);
  setMuted(true, "b");
  expect(unreadEverywhere(all)).toBe(3);
  setMuted(false, "a", "a0");
  setMuted(false, "b");
  expect(unreadEverywhere(all)).toBe(9);
});

test("a message request counts once while its message hasn't come", () => {
  expect(unreadEverywhere([server("r", [[0, 0]], true)])).toBe(1);
  expect(unreadEverywhere([server("r", [[2, 0]], true)])).toBe(2);
});
