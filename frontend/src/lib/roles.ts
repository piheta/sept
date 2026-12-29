import { inWords } from "./lists";
import type { Channel, Member, Role, Server } from "./types";

/** What a role can have. Names are written in them. */
export const colours: Record<string, string> = {
  amber: "#f5b85a",
  coral: "#ff8f8f",
  pink: "#f29ae0",
  purple: "#b79bff",
  blue: "#7cc4ff",
  teal: "#69dbb4",
  green: "#b4dc6a",
};

/** What a role can let people do. */
export const rights = {
  page: "Change the server page",
  channels: "Add and change channels",
  delete: "Delete what others wrote",
};
export type Right = keyof typeof rights;

const memberOf = (server: Server, key: string) => server.members.find((m) => m.key === key);

/** Someone's roles. The first gives their name its colour. */
export const rolesOf = (server: Server, member?: Member) =>
  server.roles.filter((r) => member?.roles.includes(r.id));

/** Whether someone is the owner or has a role like that. */
const allowed = (server: Server, member: Member | undefined, like: (role: Role) => boolean) =>
  !!member?.owner || rolesOf(server, member).some(like);

/** Whether someone may change something for everyone. */
export const can = (server: Server, key: string, what: Right) =>
  allowed(server, memberOf(server, key), (r) => r.can.includes(what));

/** Whether someone can write in a channel. */
export const canWrite = (server: Server, key: string, { write }: Channel) =>
  !write || allowed(server, memberOf(server, key), (r) => write.includes(r.id));

export const colourOf = (server: Server | null, key: string): string | undefined =>
  server ? colours[rolesOf(server, memberOf(server, key))[0]?.colour ?? ""] : undefined;

/** How many people have a role. */
export const having = (server: Server, id: string) =>
  server.members.filter((m) => m.roles.includes(id)).length;

export const headcount = (people: number) =>
  people === 1 ? "1 person" : people ? `${people} people` : "Nobody";

/** Which of the roles that a channel names there still are. */
export const rolesIn = (server: Server, ids: string[]) =>
  server.roles.filter((r) => ids.includes(r.id));

/** Says who can write in a channel that isn't for everyone. */
export const onlyThey = (server: Server, write: string[]) =>
  `Only ${inWords(rolesIn(server, write).map((r) => r.name)) || "the owner"} can write here.`;

/**
 * The members as the server's page lists them: whoever is online by their first role, and then the
 * others. In each group they come by name, but the owner first.
 */
export function groupsOf(server: Server): { title: string; colour?: string; members: Member[] }[] {
  const all = [...server.members].sort((a, b) => Number(b.owner) - Number(a.owner));
  const online = all.filter((m) => m.online);
  const having = (role?: Role) => online.filter((m) => rolesOf(server, m)[0] === role);
  return [
    ...server.roles.map((r) => ({ title: r.name, colour: colours[r.colour], members: having(r) })),
    { title: "Members", members: having() },
    { title: "Offline", members: all.filter((m) => !m.online) },
  ].filter((group) => group.members.length);
}
