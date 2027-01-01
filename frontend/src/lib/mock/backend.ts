import { inOrder } from "../lists";
import type {
  Backend,
  Channel,
  DesktopStatus,
  Events,
  Message,
  Place,
  Profile,
  Server,
  UpdateStatus,
} from "../types";
import {
  admin,
  bare,
  broken,
  chat,
  files,
  invited,
  me,
  message,
  messages,
  newId,
  people,
  pictures,
  state,
} from "./data";
import { drawScreen, kindOf } from "./screen";
import { ChatWindows, pass, share } from "./windows";

type Handlers = { [K in keyof Events]: Set<(data: Events[K]) => void> };
const handlers: Handlers = {
  state: new Set(),
  messages: new Set(),
  notify: new Set(),
  typing: new Set(),
  still: new Set(),
  link: new Set(),
  file: new Set(),
  update: new Set(),
  idle: new Set(),
  open: new Set(),
  closed: new Set(),
  windows: new Set(),
  leaving: new Set(),
  keys: new Set(),
};

const uploads = new Map<string, { file: File; width: number; height: number }>();
const invites = new Map<string, number>();

function hear<K extends keyof Events>(event: K, data: Events[K]) {
  for (const handler of handlers[event]) handler(data);
}

function emit<K extends keyof Events>(event: K, data: Events[K]) {
  hear(event, data);
  pass(event, data);
}
const windows = new ChatWindows(emit);

/** The app sends JSON, too. And what a dialog hands over can be a proxy, which has no clone. */
const copy = <T>(value: T): T => JSON.parse(JSON.stringify(value));

export const changed = () => emit("state", copy(state));

const wait = (ms = 40) => new Promise((resolve) => setTimeout(resolve, ms));

function server(id: string): Server {
  const found = state.servers.find((s) => s.id === id);
  if (!found) throw new Error("that server is gone");
  return found;
}

function find(id: string): Message {
  for (const list of messages.values()) {
    const found = list.find((m) => m.id === id);
    if (found) return found;
  }
  throw new Error("that message is gone");
}

const touched = (s: string, channel: string) => emit("messages", { server: s, channel });

function incoming(s: string, channel: string, who: string, text: string, from = 0) {
  messages.get(channel)!.push(message(channel, who, Date.now(), text, { from }));
  const mention = text.includes(me.key);
  const target = server(s).channels.find((c) => c.id === channel)!;
  target.unread++;
  if (mention) target.mentions++;
  changed();
  touched(s, channel);
  const { peer, request } = server(s);
  if (peer) server(s).latest = Date.now();
  emit("notify", {
    server: s,
    channel,
    name: people[who].name,
    text,
    mention,
    chat: !!peer,
    request,
  });
}

/** Turns someone's camera on or off, in the calls they are in. */
function filming(who: string, on = true) {
  const { key } = people[who];
  for (const p of state.servers.flatMap((s) => s.calls.flatMap((c) => c.participants))) {
    if (p.key !== key) continue;
    p.shares = p.shares.filter((s) => s.kind !== "camera");
    if (on) p.shares.push({ id: `${p.session}-camera`, kind: "camera" });
  }
  changed();
}

/** Has a device turn up that someone had before their words brought them back. */
function lost() {
  state.me!.devices.unshift({ key: newId(), name: "Another device", by: me.key });
  changed();
}

/** Has the other device ask, while someone adds one. */
const asking = (asks: string) => emit("link", { asks, done: false, reason: "" });

let nextId = 1;

/** What the system would show. `mock.notes` has it. */
const notes: { place: Place; title: string; text: string }[] = [];
const desktop: DesktopStatus = { notifies: !!state.me, tray: true, keeps: true, atLogin: false };

const update: UpdateStatus = {
  current: "0.1.0",
  next: "",
  stage: "",
  fixed: false,
  failed: "",
  updated: false,
};

function updating(change: Partial<UpdateStatus>) {
  Object.assign(update, change);
  emit("update", { ...update });
}

function nodesChanged() {
  state.onlyOwn &&= state.nodes.length > 0;
  changed();
}

const codeOf = (link: string) => link.slice("sept://join/".length).split("@")[0];
const nodeOf = (link: string) => link.split("@").slice(1).at(-1) ?? state.official[0];
/** Invites that someone asked for. */
const asked = new Set<string>();

/** Keeps a picture and returns its id. */
function kept(picture: Blob | null, gif?: File) {
  if (!picture) return "";
  const id = `p${nextId++}`;
  pictures.set(id, URL.createObjectURL(picture));
  if (!gif) return id;
  pictures.set(`${id}-gif`, URL.createObjectURL(gif));
  return `${id}.${id}-gif`;
}

function show(change: Partial<Profile>) {
  const { key, profile } = state.me ?? me;
  Object.assign(profile, change);
  for (const s of state.servers)
    for (const m of s.members) if (m.key === key) m.profile = { ...profile };
  changed();
}

const demo: Backend = {
  async getState() {
    await wait();
    if (broken) throw new Error("the database is locked by another copy of Sept");
    return copy(state);
  },
  async setName(name) {
    await wait();
    const trimmed = name.trim();
    if (!trimmed) throw new Error("a name can't be empty");
    state.me = { ...(state.me ?? me), name: trimmed };
    for (const s of state.servers)
      for (const m of s.members) if (m.key === me.key) m.name = trimmed;
    changed();
  },
  async newWords() {
    return "river autumn puzzle lemon orbit velvet harbor clock maple rocket silver tiger";
  },
  async setUp(name, words, back) {
    const count = words.trim().split(/[\s,;]+/).length;
    if (count !== 12) throw new Error(`it takes 12 words, and these are ${count}`);
    me.device = me.devices[0].key = newId();
    await backend.setName(name);
    if (back) setTimeout(lost, 3000); // as if a friend had let them in
  },
  async setAbout(text) {
    await wait();
    show({ about: text });
  },
  async setPicture(part, picture, gif) {
    await wait();
    show({ [part]: kept(picture, gif) });
  },
  pictureUrl: (id) => pictures.get(id) ?? "",
  async fetchGif(id) {
    await wait(300);
    return pictures.get(id)!;
  },
  async offerLink() {
    await wait(300);
    return `K7QM2-XH4RD${state.onlyOwn ? `@${state.nodes[0]}` : ""}`;
  },
  async linkTo(code) {
    await wait(300);
    if (!/^\w{5}-?\w{5}(@|$)/.test(code)) throw new Error("that isn't a code from Sept");
    setTimeout(asking, 1000, me.name);
  },
  async acceptLink() {
    await wait(state.me ? 300 : 3000);
    (state.me ??= me).devices.push({ key: newId(), name: "Phone", by: me.device });
    changed();
    emit("link", { asks: "", done: true, reason: "" });
  },
  async cancelLink() {},
  async removeDevices(keys) {
    await wait(300);
    state.me!.devices = state.me!.devices.filter((d) => !keys.includes(d.key));
    changed();
  },
  async erase() {
    location.search = "?mock=welcome";
  },
  async addNode(address) {
    await wait(300);
    const node = address.split("@").at(-1)!;
    if (node.startsWith("down"))
      throw new Error(`can't reach a node at ${node}: nothing is running there`);
    if (!state.nodes.includes(node)) state.nodes.push(node);
    nodesChanged();
  },
  async removeNode(node) {
    await wait();
    state.nodes = state.nodes.filter((n) => n !== node);
    nodesChanged();
  },
  async preferNode(node) {
    await wait();
    state.nodes = [node, ...state.nodes.filter((n) => n !== node)];
    nodesChanged();
  },
  async onlyOwnNodes(on) {
    await wait();
    state.onlyOwn = on;
    nodesChanged();
  },
  async moveServer(id, node) {
    await wait(300);
    server(id).node = node;
    server(id).online = true;
    changed();
  },
  async newKey(id, without) {
    await wait(300);
    const s = server(id);
    const all = [...s.members, ...s.removed];
    s.members = all.filter((m) => !without.includes(m.key));
    s.removed = all
      .filter((m) => without.includes(m.key))
      .map((m) => ({ ...m, online: false, roles: [] }));
    for (const call of s.calls)
      call.participants = call.participants.filter((p) => !without.includes(p.key));
    changed();
  },
  async createServer(name) {
    await wait(300);
    const id = `new${nextId++}`;
    const general: Channel = {
      id: `${id}-general`,
      name: "general",
      kind: "text",
      write: null,
      unread: 0,
      mentions: 0,
    };
    const voice: Channel = {
      id: `${id}-voice`,
      name: "Voice",
      kind: "voice",
      write: null,
      unread: 0,
      mentions: 0,
    };
    messages.set(general.id, []);
    state.servers.push({
      ...structuredClone(bare),
      id,
      name,
      since: Date.now(),
      node: state.nodes[0] ?? state.official[0],
      owner: true,
      online: true,
      channels: [general, voice],
      roles: [admin],
      members: [{ ...state.me!, online: true, owner: true, roles: [] }],
      calls: [],
    });
    changed();
    return id;
  },
  async joinServer(invite) {
    await wait(300);
    if (!invite.startsWith("sept:")) throw new Error("that isn't a Sept invite");
    const id = await this.createServer("Joined server");
    const { id: known = id, ...card } = invited.get(codeOf(invite)) ?? {};
    Object.assign(server(id), { id: known, owner: false, node: nodeOf(invite), ...card });
    changed();
    return known;
  },
  async readInvite(place, link, ask) {
    const node = nodeOf(link);
    const card = { node, id: "", name: "", icon: "", problem: "" as const };
    if (ask) asked.add(link);
    if (!asked.has(link) && state.servers.find((s) => s.id === place)?.node !== node) return card;
    await wait(300);
    if (state.servers.some((s) => s.node === node && !s.online))
      return { ...card, problem: "away" };
    const found = invited.get(codeOf(link));
    return found ? { ...card, ...found } : { ...card, problem: "ended" };
  },
  async leaveServer(id) {
    await wait();
    state.servers.splice(state.servers.indexOf(server(id)), 1);
    changed();
  },
  async editServer(id, name, about) {
    await wait();
    Object.assign(server(id), { name, about });
    changed();
  },
  async setServerPicture(id, part, picture, gif) {
    await wait();
    server(id)[part] = kept(picture, gif);
    changed();
  },
  async arrangeChannels(id, order) {
    await wait();
    server(id).channels = inOrder(server(id).channels, order);
    changed();
  },
  async saveRole(s, role) {
    await wait();
    const { roles } = server(s);
    const at = role.id ? roles.findIndex((r) => r.id === role.id) : roles.length;
    if (at < 0) throw new Error("that role is gone");
    roles[at] = { ...role, id: role.id || `r${nextId++}` };
    changed();
    return roles[at].id;
  },
  async deleteRole(s, id) {
    await wait();
    const { roles, members } = server(s);
    server(s).roles = roles.filter((r) => r.id !== id);
    for (const m of members) m.roles = m.roles.filter((r) => r !== id);
    changed();
  },
  async giveRole(s, person, id, on) {
    await wait();
    const target = server(s).members.find((m) => m.key === person)!;
    target.roles = target.roles.filter((r) => r !== id).concat(on ? id : []);
    changed();
  },
  async arrangeRoles(s, order) {
    await wait();
    server(s).roles = inOrder(server(s).roles, order);
    changed();
  },
  async invite(id, alone) {
    await wait();
    const { node } = server(id);
    const others = alone ? 0 : (invites.get(id) ?? 0);
    invites.set(id, others + 1);
    const code = `KX4QZ7MBW2TR6HDNP3VYLC5F${20 + others}`;
    return {
      link: `sept://join/${code}${state.official.includes(node) ? "" : `@${node}`}`,
      others: others > 0,
    };
  },
  async openChat(key) {
    await wait();
    const found = state.servers.find((s) => s.peer === key);
    if (found) return found.id;
    const who = Object.keys(people).find((n) => people[n].key === key);
    if (!who) throw new Error("you can only write to people you share a server with");
    const id = `chat-${nextId++}`;
    messages.set(id, []);
    state.servers.push(chat(id, who));
    changed();
    return id;
  },
  async acceptChat(id) {
    await wait();
    Object.assign(server(id), { request: false, asks: "" });
    changed();
  },
  async declineChat(id) {
    await wait();
    state.servers.splice(state.servers.indexOf(server(id)), 1);
    changed();
  },
  async saveChannel(s, id, name, kind, write) {
    await wait();
    const { channels } = server(s);
    const existing = channels.find((c) => c.id === id);
    if (existing) Object.assign(existing, { name, write });
    else if (id) throw new Error("that channel is gone");
    else {
      id = `c${nextId++}`;
      channels.push({ id, name, kind, write, unread: 0, mentions: 0 });
      if (kind === "text") messages.set(id, []);
    }
    changed();
    return id;
  },
  async deleteChannel(s, id) {
    await wait();
    const target = server(s);
    target.channels = target.channels.filter((c) => c.id !== id);
    changed();
  },
  async messages(_, channel, before, limit) {
    await wait();
    const list = messages.get(channel) ?? [];
    const end = before ? list.findIndex((m) => m.id === before) : list.length;
    return copy(list.slice(Math.max(0, end - limit), end));
  },
  async upload(_, file, size, onprogress, signal) {
    for (let step = 1; step <= 10; step++) {
      await wait(Math.min(150, file.size / 20_000));
      signal.throwIfAborted();
      onprogress((file.size * step) / 10);
    }
    const id = `f${nextId++}`;
    uploads.set(id, { file, ...size });
    return id;
  },
  dropUpload: (id) => void uploads.delete(id),
  async fetchFile(_s, _m, _i, file) {
    const data = files.get(file.id);
    for (let step = 1; step <= 5; step++) {
      await wait(60);
      emit("file", { id: file.id, done: (file.size * step) / 5 });
    }
    if (!data) throw new Error("the node doesn't have this file any more");
    const picture = await createImageBitmap(await data).catch(() => null);
    const pixels = picture ? picture.width * picture.height : 0;
    return { url: URL.createObjectURL(await data), pixels };
  },
  async saveFile() {},
  async send(s, channel, text, replyTo, ids) {
    await wait();
    if (text.startsWith("/fail")) throw new Error("the database is full");
    const original = replyTo ? find(replyTo) : null;
    const { online } = server(s);
    messages.get(channel)!.push({
      id: newId(),
      channel,
      key: me.key,
      name: state.me!.name,
      sentAt: Date.now(),
      from: 0,
      edited: 0,
      pending: !online,
      text,
      reply: original && {
        id: original.id,
        key: original.key,
        name: original.name,
        text: original.text || original.files[0]?.name,
      },
      reactions: [],
      files: ids.map((id) => {
        const { file, width, height } = uploads.get(id)!;
        files.set(id, file);
        return { id, name: file.name, type: file.type, size: file.size, width, height };
      }),
    });
    touched(s, channel);
    if (server(s).peer) {
      Object.assign(server(s), { request: false, latest: Date.now() });
      changed();
    }
    if (s === "lab" && text.includes("?")) {
      setTimeout(() => emit("typing", { server: s, channel, key: people.zydar.key }), 500);
      setTimeout(() => incoming(s, channel, "zydar", "good question, let me check"), 2500);
    }
  },
  async edit(s, id, text) {
    await wait();
    const target = find(id);
    Object.assign(target, { text, edited: Date.now() });
    touched(s, target.channel);
    changed();
  },
  async remove(s, id) {
    await wait();
    const { plans, pinned } = server(s);
    server(s).plans = plans.filter((p) => p.id !== id);
    server(s).pinned = pinned.filter((m) => m.id !== id);
    changed();
    if (plans.some((p) => p.id === id)) return;
    const target = find(id);
    const list = messages.get(target.channel)!;
    list.splice(list.indexOf(target), 1);
    for (const m of list) if (m.reply?.id === id) m.reply.text = "";
    touched(s, target.channel);
  },
  async pin(s, id, on) {
    await wait();
    const others = server(s).pinned.filter((m) => m.id !== id);
    server(s).pinned = on ? [find(id), ...others] : others;
    changed();
  },
  async savePlan(s, plan) {
    await wait();
    if (plan.end && plan.end < plan.start.slice(0, 10))
      throw new Error("the last day is before the first");
    const others = server(s).plans.filter((p) => p.id !== plan.id);
    const mine = plan.id ? plan : { ...plan, id: newId(), key: me.key, going: [me.key] };
    server(s).plans = [...others, mine].sort((a, b) => a.start.localeCompare(b.start));
    changed();
  },
  async react(s, id, emote, on) {
    await wait();
    const plan = server(s).plans.find((p) => p.id === id);
    if (plan) {
      plan.going = plan.going.filter((k) => k !== me.key).concat(on ? me.key : []);
      return changed();
    }
    const target = find(id);
    let reaction = target.reactions.find((r) => r.emote === emote);
    if (!reaction) target.reactions.push((reaction = { emote, keys: [] }));
    reaction.keys = reaction.keys.filter((k) => k !== me.key);
    if (on) reaction.keys.push(me.key);
    target.reactions = target.reactions.filter((r) => r.keys.length);
    touched(s, target.channel);
  },
  async markRead(s, channel) {
    const target = server(s).channels.find((c) => c.id === channel);
    if (target) target.unread = target.mentions = 0;
    changed();
  },
  async typing() {},
  async lookAt(server, screen) {
    await wait();
    const canvas = Object.assign(document.createElement("canvas"), { width: 320, height: 180 });
    const g = canvas.getContext("2d")!;
    g.scale(1 / 4, 1 / 4);
    drawScreen(g, kindOf(screen), 40);
    const picture = canvas.toDataURL("image/jpeg", 0.5).split(",")[1];
    emit("still", { server, screen, picture, at: Date.now() - 3 * 60_000 });
  },
  async search(s, query) {
    await wait(120);
    const q = query.toLowerCase();
    return server(s)
      .channels.flatMap((c) => messages.get(c.id) ?? [])
      .filter((m) => m.text.toLowerCase().includes(q))
      .sort((x, y) => y.sentAt - x.sentAt)
      .slice(0, 100);
  },
  async desktopStatus() {
    return { ...desktop };
  },
  async allowNotifications() {
    await wait(600);
    return (desktop.notifies = true);
  },
  async notify(place, title, text) {
    if (!desktop.notifies) throw new Error("notifications are not allowed for this application");
    notes.push({ place, title, text });
  },
  async setUnread(count) {
    document.title = count ? `Sept (${count})` : "Sept";
  },
  async keepRunning(on) {
    desktop.keeps = on;
  },
  async startAtLogin(on) {
    desktop.atLogin = on;
  },
  async showButtons() {},
  async keepOnTop() {},
  async movePopout() {},
  async shapePopouts() {},
  async roundCorners() {
    return false;
  },
  async openChatWindow(place, _title, at) {
    windows.open(place, at);
  },
  async chatWindows() {
    return windows.places;
  },
  async closeChatWindow(place) {
    windows.close(place);
  },
  async chatInFront(place, on) {
    windows.look(place, on);
  },
  async holdChat(place, on) {
    windows.hold(place, on);
  },
  async nameWindow(title) {
    document.title = title;
  },
  async openInMain(place) {
    globalThis.focus();
    emit("open", place);
  },
  async pressInMain(keys, show) {
    if (show) globalThis.focus();
    emit("keys", keys);
  },
  async pageShown() {
    return { ...update };
  },
  async checkUpdate() {
    updating({ stage: "checking", failed: "" });
    await wait(400);
    updating({ stage: "" });
  },
  async restartUpdate() {
    location.reload();
  },
  on(event, handler) {
    handlers[event].add(handler);
    return () => handlers[event].delete(handler);
  },
};

export const backend = share(demo, (event, data) => hear(event, data as never));

// Lets tests and the console play other people.
Object.assign(window, {
  mock: { incoming, emit, state, changed, people, updating, filming, asking, notes, desktop },
});
