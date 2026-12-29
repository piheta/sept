import { expect, test } from "bun:test";
import { can, canWrite, colourOf, colours, groupsOf, onlyThey, rolesOf } from "../src/lib/roles";
import type { Channel, Member, Role, Server } from "../src/lib/types";

const role = (id: string, name: string, colour: string, ...can: string[]): Role => ({
  id,
  name,
  colour,
  can,
});
const member = (key: string, { online = true, owner = false }, ...roles: string[]) =>
  ({ key, name: key, online, owner, roles }) as Member;
const channel = (write: string[] | null) => ({ kind: "text", write }) as Channel;

const server = {
  roles: [
    role("a", "Admin", "amber", "page", "delete"),
    role("c", "Crew", "blue", "channels"),
    role("e", "Empty", "a colour of later"),
  ],
  members: [
    member("Bex", {}, "c", "a"),
    member("Kai", {}, "c"),
    member("Liv", { online: false }, "a"),
    member("Ola", {}),
    member("Pia", { owner: true }),
    member("Sam", {}, "e"),
    member("Tom", {}, "deleted"),
  ],
} as Server;

test("members are listed by the first of their roles", () => {
  const names = groupsOf(server).map((g) => `${g.title}: ${g.members.map((m) => m.key).join()}`);
  expect(names).toEqual([
    "Admin: Bex",
    "Crew: Kai",
    "Empty: Sam",
    "Members: Pia,Ola,Tom",
    "Offline: Liv",
  ]);
  const alone = { roles: server.roles, members: [member("Pia", { owner: true })] } as Server;
  expect(groupsOf(alone).map((g) => g.title)).toEqual(["Members"]);
});

test("a name has the colour of the first role", () => {
  expect(rolesOf(server, server.members[0]).map((r) => r.name)).toEqual(["Admin", "Crew"]);
  expect(colourOf(server, "Bex")).toBe(colours.amber);
  expect(colourOf(server, "Kai")).toBe(colours.blue);
  for (const plain of ["Ola", "Pia", "Sam", "Tom", "nobody"])
    expect(colourOf(server, plain)).toBeUndefined();
  expect(colourOf(null, "Bex")).toBeUndefined();
});

test("what roles allow adds up, and the owner can do everything", () => {
  const able = (key: string) =>
    (["page", "channels", "delete"] as const).filter((what) => can(server, key, what)).join();
  expect(able("Bex")).toBe("page,channels,delete");
  expect(able("Kai")).toBe("channels");
  expect(able("Pia")).toBe("page,channels,delete");
  for (const other of ["Ola", "Sam", "Tom", "nobody"]) expect(able(other)).toBe("");
});

test("a channel can be for some to write in", () => {
  const writers = (write: string[] | null) =>
    server.members
      .map((m) => m.key)
      .filter((key) => canWrite(server, key, channel(write)))
      .join();
  expect(writers(null)).toBe("Bex,Kai,Liv,Ola,Pia,Sam,Tom");
  expect(writers(["c"])).toBe("Bex,Kai,Pia");
  expect(writers(["c", "e"])).toBe("Bex,Kai,Pia,Sam");
  expect(writers([])).toBe("Pia");
  expect(writers(["deleted"])).toBe("Pia"); // nobody has a role that is gone

  expect(onlyThey(server, ["c", "a"])).toBe("Only Admin and Crew can write here.");
  expect(onlyThey(server, ["deleted"])).toBe("Only the owner can write here.");
});
