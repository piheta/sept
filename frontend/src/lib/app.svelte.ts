import { reason } from "./reason";
import { Chat } from "./chat.svelte";
import { inWords, unreadOf } from "./lists";
import { LiveScreens, screensOf } from "./live";
import { desktop } from "./desktop.svelte";
import { plain } from "./markdown";
import { isMuted, unreadEverywhere } from "./muted.svelte";
import { own } from "./own";
import { isMac, isMacWebKit } from "./platform";
import { can, canWrite, type Right } from "./roles";
import { backend, call } from "./services";
import { play, stayAwake, type Sound } from "./sounds";
import { serversInOrder } from "./order.svelte";
import { sidebar } from "./sidebar.svelte";
import type { Place as Spot } from "./split.svelte";
import { load, save } from "./storage";
import { windows } from "./windows.svelte";
import type {
  CallStatus,
  Channel,
  Device,
  Events,
  Me,
  Member,
  Message,
  Participant,
  Plan,
  Profile,
  Role,
  Place,
  Server,
  State,
} from "./types";

export type SettingsSection =
  "profile" | "audio" | "connection" | "notifications" | "shortcuts" | "updates";

/** What the sidebar lists. The settings tab also shows its page in the main panel. */
/** Someone we can write to, with our chat with them if there is one. */
export interface Person {
  key: string;
  name: string;
  /** Connected anywhere we can see. */
  online: boolean;
  chat: Server | null;
  /** True for ourselves, whose chat holds notes that nobody else gets. */
  me: boolean;
}

export type Tab = "people" | "servers" | "settings";

export type Dialog =
  | { kind: "add-server"; tab: "create" | "join" }
  | { kind: "invite"; server: string }
  | { kind: "edit-server"; server: string }
  | { kind: "move-server"; server: string }
  | { kind: "remove-member"; server: string; person: string }
  | { kind: "leave-server"; server: string }
  | { kind: "channel"; server: string; channel?: Channel }
  | { kind: "delete-channel"; server: string; channel: Channel }
  | { kind: "roles"; server: string }
  | { kind: "role"; server: string; role?: Role }
  | { kind: "delete-role"; server: string; role: Role }
  | { kind: "delete-message"; server: string; message: Message }
  | { kind: "plan"; server: string; plan?: Plan }
  | { kind: "delete-plan"; server: string; plan: Plan }
  | { kind: "leave-window" }
  | { kind: "add-device" }
  | { kind: "remove-device"; device: Device | null }
  | { kind: "erase" };

export interface Toast {
  id: number;
  tone: "error" | "info";
  title: string;
  text: string;
  /** A device of ours, if it's about that. Then it stays until someone answers it. */
  device?: Device;
  /** Whether that was there before our words brought us back. */
  lost?: boolean;
}

/** Whether someone is at our window. A closed one may still claim to have the focus. */
export const inFront = () => document.hasFocus() && !document.hidden;

const TYPING_MS = 6000;
/** How long the picture of a screen will do before we ask whether there is a newer one. */
const STILL_MS = 60_000;
let nextToast = 1;
let nextPane = 1;

/** A channel, a private chat or a server's page on screen. Side by side, there are two. */
export class Pane {
  readonly id = nextPane++;
  serverId = $state("");
  /** Empty for a server's page. */
  channelId = $state("");
  /** The messages, for a text channel. */
  chat = $state.raw<Chat | null>(null);
  /** True while the newest message is in view. */
  atPresent = $state(true);
  /** How far its panel stops short of the bottom: a chat's composer, and what sits
      above it. The line around the active side goes around the panel alone. */
  below = $state(0);
  /** Puts a mention in this pane's message box, while there is one on screen. */
  mention: ((member: Member) => void) | null = null;

  server = $derived(app.find(this.serverId));
  channel = $derived(this.server?.channels.find((c) => c.id === this.channelId) ?? null);

  constructor(server = "", channel = "") {
    this.serverId = server;
    this.channelId = channel;
  }

  shows(server: string, channel: string) {
    return this.serverId === server && this.channelId === channel;
  }
}

/** Where a place goes next to what is open: on one side, or in place of a pane. */
export type Where = "left" | "right" | Pane;

type Layout = { places: { server: string; channel: string }[]; active: number };

/** The panes saved last time, or one pane with the server an older version saved. */
function restore(): { panes: Pane[]; active: Pane } {
  if (own) {
    const pane = new Pane(own.server, own.channel);
    return { panes: [pane], active: pane };
  }
  const saved = load<Layout | null>("panes", null);
  const places = saved?.places.filter((p) => p.server).slice(0, 2) ?? [];
  if (!places.length) {
    const pane = new Pane(load("server", ""));
    return { panes: [pane], active: pane };
  }
  const panes = places.map((p) => new Pane(p.server, p.channel));
  return { panes, active: panes[saved!.active] ?? panes[0] };
}

class App {
  snapshot = $state.raw<State | null>(null);
  loadError = $state("");

  /** What is on screen. Usually one pane, or two side by side. */
  #restored = restore();
  panes = $state.raw<Pane[]>(this.#restored.panes);
  #activeId = $state(this.#restored.active.id);
  /** The pane that the sidebar opens things in, and that shortcuts act on. */
  pane = $derived(this.panes.find((p) => p.id === this.#activeId) ?? this.panes[0]);
  /** Whether the main area is wide enough for two panes. Set by the layout. */
  roomForTwo = $state(true);
  /** The panes on screen: only the active one when there's no room for two. */
  shown = $derived(this.roomForTwo ? this.panes : [this.pane]);
  /** Two panes side by side. */
  split = $derived(this.shown.length > 1);
  /** Those of our devices that nobody has to hear about here any more. */
  #devices: string[] = load("devices", []);

  dialog = $state.raw<Dialog | null>(null);
  toasts = $state.raw<Toast[]>([]);
  tab = $state<Tab>("servers");
  section = $state<SettingsSection>("profile");
  query = $state("");
  /** Set to move the focus to the search field, which then clears it. */
  wantsSearch = $state(false);
  soundsOn = $state(load("sounds", true));

  #typing = $state<Record<string, number>>({});
  /** What the screens looked like that we don't watch, by server and screen. See lookAt. */
  stills = $state<Record<string, { url: string; at: number; got: number }>>({});
  #screens = new LiveScreens();
  /** The screen or camera that we want large, or "". */
  picked = $state("");
  /** Whether we want everything the same size. Otherwise shared screens are larger. */
  even = $state(false);

  /** Servers and private chats. */
  #all = $derived(this.snapshot?.servers ?? []);
  /** In the order this person put them in. */
  servers = $derived(serversInOrder(this.#all.filter((s) => !s.peer)));
  /** Private chats, the latest first. */
  chats = $derived(this.#all.filter((s) => s.peer).sort((a, b) => b.latest - a.latest));
  /** Whether someone mentioned us, or wrote to us in private, and we haven't read it. */
  mentioned = $derived(this.servers.some((s) => mentionsOf(s)));
  written = $derived(this.chats.some((c) => c.request || unreadOf(c)));
  /** How many of those there are. A request to chat counts as one. */
  waiting = $derived(
    this.servers.reduce((n, s) => n + mentionsOf(s), 0) +
      this.chats.reduce((n, c) => n + (unreadOf(c) || (c.request ? 1 : 0)), 0),
  );
  me = $derived(this.snapshot?.me ?? null);
  /** What is open in the active pane: a server, or a private chat. */
  server = $derived(this.pane.server);
  channel = $derived(this.pane.channel);
  get serverId() {
    return this.pane.serverId;
  }
  get channelId() {
    return this.pane.channelId;
  }
  /**
   * Who we can write to: ourselves first, for notes, then everyone we share a server or a
   * chat with. Online first, then whoever we talked to last, then by name.
   */
  people = $derived.by(() => {
    const found = new Map<string, Person>();
    for (const s of this.#all)
      for (const m of s.members) {
        if (m.key === this.me?.key) continue;
        const known = found.get(m.key);
        found.set(m.key, {
          key: m.key,
          name: known?.name ?? m.name,
          online: !!known?.online || m.online,
          chat: null,
          me: false,
        });
      }
    for (const chat of this.chats) {
      const person = found.get(chat.peer);
      if (person) person.chat = chat;
    }
    const others = [...found.values()].sort(
      (a, b) =>
        Number(b.online) - Number(a.online) ||
        (b.chat?.latest ?? 0) - (a.chat?.latest ?? 0) ||
        a.name.localeCompare(b.name),
    );
    const me = this.me;
    if (!me) return others;
    const notes = this.chats.find((c) => c.peer === me.key) ?? null;
    return [{ key: me.key, name: me.name, online: true, chat: notes, me: true }, ...others];
  });
  /** By their id. People look the same in every server. */
  profiles = $derived.by(() => {
    const all: Record<string, Profile> = {};
    for (const s of this.#all) for (const m of everyoneIn(s)) all[m.key] = m.profile;
    if (this.me) all[this.me.key] = this.me.profile;
    return all;
  });
  callServer = $derived(this.servers.find((s) => s.id === call.server) ?? null);
  callChannel = $derived(this.callServer?.channels.find((c) => c.id === call.channel) ?? null);
  callPeople = $derived(
    this.callServer?.calls.find((c) => c.channel === call.channel)?.participants ?? [],
  );

  /** The pane that shows the call we're in, if one does. */
  callPane = $derived(
    call.status === "idle"
      ? null
      : (this.shown.find((p) => p.shows(call.server, call.channel)) ?? null),
  );

  /** The pane that shows a small player for a screen we watch, when none shows the call. */
  miniPane = $derived(
    this.callPane ? null : [this.pane, ...this.shown].find((p) => p.channel?.kind !== "voice"),
  );

  /** A server or a private chat, by id. */
  find(id: string): Server | null {
    return this.#all.find((s) => s.id === id) ?? null;
  }

  /** Whether we may change something for everyone in a server. */
  can(server: Server, what: Right) {
    return can(server, this.me?.key ?? "", what);
  }

  canWrite(server: Server, channel: Channel) {
    return canWrite(server, this.me?.key ?? "", channel);
  }

  /** Whether the other of two panes on screen shows a channel, or without one a server's page. */
  elsewhere(server: string, channel: string) {
    return (
      this.split &&
      !this.pane.shows(server, channel) &&
      this.shown.some((p) => p.shows(server, channel))
    );
  }

  /** What the window of a chat is called. */
  titleOf(server: Server, channel: Channel) {
    if (!server.peer) return `#${channel.name} in ${server.name}`;
    return this.nameOf(server.peer, server) + (server.peer === this.me?.key ? " (you)" : "");
  }

  /** Asks for the pictures of screens, unless we just did. */
  lookAt(server: string, screens: { id: string }[]) {
    for (const { id } of screens) {
      const got = this.stills[`${server}/${id}`]?.got ?? 0;
      if (Date.now() - got > STILL_MS) backend.lookAt(server, id).catch(() => {});
    }
  }

  /** Drops those of screens that nobody shares any more. */
  #forgetStills() {
    for (const id of Object.keys(this.stills)) {
      const shared = this.servers.some(({ id: server, calls }) =>
        calls.some((c) =>
          c.participants.some((p) => screensOf(p).some((s) => id === `${server}/${s.id}`)),
        ),
      );
      if (!shared) delete this.stills[id];
    }
  }

  /** Who is typing in what a pane shows. */
  typingIn(pane: Pane) {
    const here = `${pane.serverId}/${pane.channelId}/`;
    return Object.keys(this.#typing)
      .filter((id) => id.startsWith(here))
      .map((id) => this.nameOf(id.slice(id.lastIndexOf("/") + 1), pane.server));
  }

  #saveLayout() {
    if (own) return;
    const places = this.panes.map((p) => ({ server: p.serverId, channel: p.channelId }));
    save("panes", { places, active: this.panes.indexOf(this.pane) } satisfies Layout);
  }

  async start() {
    backend.on("state", (s) => this.#setState(s));
    backend.on("messages", ({ server, channel }) => {
      for (const pane of this.panes) {
        if (pane.chat?.server === server && pane.chat.channel === channel) void this.#refresh(pane);
      }
    });
    backend.on("typing", ({ server, channel, key }) => {
      if (key === this.me?.key) return;
      const id = `${server}/${channel}/${key}`;
      this.#typing[id] = Date.now() + TYPING_MS;
      setTimeout(() => {
        if ((this.#typing[id] ?? 0) <= Date.now()) delete this.#typing[id];
      }, TYPING_MS + 50);
    });
    backend.on("still", ({ server, screen, picture, at }) => {
      const url = `data:image/jpeg;base64,${picture}`;
      this.stills[`${server}/${screen}`] = { url, at, got: Date.now() };
    });
    backend.on("notify", (n) => this.#notify(n));
    if (own) this.#startOwn(own);
    else await this.#startMain();
    await this.reload();
  }

  async #startMain() {
    backend.on("open", async ({ server, channel }) => {
      // Someone may have joined it in the window of a chat just now.
      if (!this.find(server)) this.#setState(await backend.getState());
      if (this.find(server)) this.open(server, channel);
    });
    backend.on("closed", () => void this.#closed());
    $effect.root(() => {
      this.#hearCall();
      this.#tellSystem();
    });
    await windows.start();
  }

  /** In the window of a chat. */
  #startOwn(own: Place) {
    const ours = (p: Place) => p.server === own.server && p.channel === own.channel;
    backend.on("leaving", (p) => {
      if (ours(p)) this.dialog = { kind: "leave-window" };
    });
  }

  /** Plays a sound when we get into a call, and when it ends for us, however that comes about. */
  #hearCall() {
    // WebKit would stop everyone's voice for a moment to wake up for the next sound.
    $effect(() => stayAwake(isMacWebKit && call.status !== "idle"));
    let before: CallStatus = "idle";
    $effect(() => {
      const wasIn = before === "connected" || before === "reconnecting";
      if (before === "connecting" && call.status === "connected") this.#play("join");
      before = call.status;
      if (wasIn && before === "idle") this.#play("hangup");
    });
  }

  /** Keeps the number on Sept's icon right, and asks for notifications once someone has a name. */
  #tellSystem() {
    const unread = $derived(unreadEverywhere(this.#all));
    const known = $derived(!!this.me);
    $effect(() => void backend.setUnread(unread).catch(() => {}));
    $effect(() => {
      if (known) desktop.meet().catch(() => {}); // the settings show what is wrong
    });
  }

  /**
   * The window closed. Nobody should be heard or seen without knowing, so that ends a call.
   * Sept itself keeps running, which people expect on a Mac and hear of once elsewhere.
   */
  async #closed() {
    if (call.status !== "idle") void this.leaveCall();
    if (isMac || load("closed", false)) return;
    const nowhere = { server: "", channel: "" };
    const text = "To quit it, use its icon next to the clock.";
    save("closed", await desktop.tell(nowhere, "Sept keeps running", text));
  }

  async reload() {
    this.loadError = "";
    try {
      this.#setState(await backend.getState());
    } catch (err) {
      this.loadError = reason(err);
    }
  }

  #setState(next: State) {
    const peopleBefore = this.callPeople.length;
    const inCall = call.status === "connected";
    this.snapshot = next;
    if (next.me && !own) this.#meetDevices(next.me);
    this.#forgetStills();

    // A second pane whose channel is gone closes, but one stays to say that we are out of
    // its server. The last one shows the server's page, or that of another.
    // The window of a chat never shows anything else.
    for (const pane of own ? [] : this.panes) {
      if (pane.channel) continue;
      const { server } = pane;
      const twin = this.panes.some((p) => p !== pane && p.server === server && !p.channel);
      const stays = server && (server.out ? !twin : !pane.channelId);
      if (this.panes.length > 1 && !stays) this.#close(pane);
      else this.#show(pane, (server ?? this.servers[0])?.id ?? "");
    }
    // Panes restored from last time get their messages.
    for (const p of this.panes) {
      if (p.channel?.kind === "text" && !p.chat) this.#show(p, p.serverId, p.channelId);
    }
    this.seen(); // a message can come before the news that it's unread

    const connected = call.status === "connected";
    const others = this.callPeople.filter((p) => p.key !== next.me?.key);
    if (this.#screens.started(`${call.server}/${call.channel}`, others, connected)) {
      this.#play("live");
    } else if (inCall && connected && peopleBefore) {
      if (this.callPeople.length > peopleBefore) this.#play("join");
      else if (this.callPeople.length < peopleBefore) this.#play("leave");
    }
  }

  /**
   * Says so when another device added one, as a thief could do that. One that we only hear of now,
   * but that was there before this one, is from before our words brought us back. It asks once
   * about all of those. After a restart it says so again, until someone has answered.
   */
  #meetDevices({ device: ours, devices }: Me) {
    const isNew = !this.#devices.includes(ours);
    let lost = true;
    for (const device of devices) {
      const { key, name, by } = device;
      if (key === ours) lost = false;
      if (this.#devices.includes(key) || this.toasts.some((t) => t.device?.key === key)) continue;
      if (isNew || by === ours || (lost && this.toasts.some((t) => t.lost))) this.#know(device);
      else if (lost)
        this.toast(
          "info",
          "Lost your other devices?",
          "Whoever has them can read and write as you.",
          device,
          lost,
        );
      else this.toast("info", "New device", `${name} was added to your devices.`, device);
    }
  }

  #know({ key }: Device) {
    save("devices", (this.#devices = [...this.#devices, key]));
  }

  /** Opens a server's page, also of one that was only just added and isn't in the state yet. */
  async openServer(id: string) {
    if (!this.find(id)) this.#setState(await backend.getState());
    this.open(id);
  }

  /** Opens a channel, a chat or a server's page in the active pane, or goes to the pane that shows it. */
  open(server: string, channel = "") {
    if (own) return void backend.openInMain({ server, channel });
    this.#showChannels(this.find(server)?.peer ? "people" : "");
    this.#show(this.pane, server, channel);
  }

  /** Makes a pane the one the sidebar opens things in. */
  focus(pane: Pane) {
    if (!this.panes.includes(pane) || pane === this.pane) return;
    this.#activeId = pane.id;
    this.#saveLayout();
    this.seen();
  }

  /**
   * Shows a channel or chat next to what is open, or in place of one of two
   * panes. Something already on screen stays where it is.
   */
  place(server: string, channel: string, where: Where) {
    const there = this.panes.find((p) => p.shows(server, channel));
    if (there) return this.focus(there);
    let pane: Pane;
    if (where instanceof Pane) {
      if (!this.panes.includes(where)) return;
      pane = where;
    } else {
      if (this.panes.length > 1) return;
      pane = new Pane();
      this.panes = where === "left" ? [pane, ...this.panes] : [...this.panes, pane];
    }
    this.#show(pane, server, channel);
    this.focus(pane);
  }

  /** Like `place`, for the private chat with someone, which may not exist yet. */
  async placeChat(key: string, where: Where) {
    await this.attempt("Couldn't open the chat", async () => {
      const chat = await this.#chatWith(key);
      if (chat?.channels[0]) this.place(chat.id, chat.channels[0].id, where);
    });
  }

  /** Opens a chat in a window of its own, where the pointer is, or beside this one. */
  async openWindow(spot: Spot, at: { x: number; y: number } | null = null) {
    await this.attempt("Couldn't open a window", async () => {
      const inside = "person" in spot;
      const server = inside ? await this.#chatWith(spot.person) : this.find(spot.server);
      const channel = server?.channels.find((c) => inside || c.id === spot.channel);
      if (!server || !channel) return;
      const place = { server: server.id, channel: channel.id };
      await windows.open(place, this.titleOf(server, channel), at);
    });
  }

  /** The private chat with someone. Starts one if there is none yet. */
  async #chatWith(key: string) {
    const known = this.chats.find((c) => c.peer === key);
    if (known) return known;
    const id = await backend.openChat(key);
    if (!this.find(id)) this.#setState(await backend.getState());
    return this.find(id);
  }

  /** Where "open beside" goes: next to the one pane, or in place of the other of two. */
  get beside(): Where {
    return this.panes.length > 1 ? this.panes.find((p) => p !== this.pane)! : "right";
  }

  /** Closes one of two panes. The other fills the space. */
  closePane(pane: Pane) {
    if (this.panes.length < 2) return;
    this.#close(pane);
    this.#saveLayout();
    this.seen();
  }

  #close(pane: Pane) {
    this.panes = this.panes.filter((p) => p !== pane);
    if (this.#activeId === pane.id) this.#activeId = this.panes[0].id;
  }

  /** Opens the private chat with someone, and starts one if there is none yet. */
  async openChat(key: string) {
    await this.attempt("Couldn't open the chat", async () => {
      const chat = await this.#chatWith(key);
      if (chat) this.openChatById(chat.id);
    });
  }

  openChatById(id: string) {
    const chat = this.find(id);
    if (chat?.channels[0]) this.open(id, chat.channels[0].id);
  }

  async acceptChat(id: string) {
    await this.attempt("Couldn't accept", () => backend.acceptChat(id));
  }

  async declineChat(id: string) {
    if (!(await this.attempt("Couldn't decline", () => backend.declineChat(id)))) return;
    for (const pane of this.panes.filter((p) => p.serverId === id)) {
      if (this.panes.length > 1) this.closePane(pane);
      else this.#show(pane, this.servers[0]?.id ?? "");
    }
  }

  showTab(tab: Tab) {
    this.tab = tab;
    this.query = "";
    this.seen();
  }

  openSettings(section = this.section) {
    this.section = section;
    sidebar.close();
    this.showTab("settings");
  }

  search() {
    sidebar.open();
    this.wantsSearch = true;
  }

  /** Leaves the settings for the list where `tab` is, if given. */
  #showChannels(tab: Tab | "" = "") {
    sidebar.close();
    if (tab && this.tab !== tab) this.showTab(tab);
    else if (this.tab === "settings") this.showTab("servers");
  }

  /** Shows something in a pane. If another pane shows it already, that one becomes active. */
  #show(pane: Pane, server: string, channel = "") {
    const there = this.panes.find((p) => p !== pane && p.shows(server, channel));
    if (there) return this.focus(there);
    if (pane.serverId === server && pane.channelId === channel && (pane.chat || !channel)) return;
    pane.serverId = server;
    pane.channelId = channel;
    this.#saveLayout();

    const shown = pane.channel;
    if (shown?.kind === "text") {
      pane.atPresent = true;
      const chat = (pane.chat = new Chat(server, channel, shown.unread, this.me?.key ?? ""));
      void chat.open().then(() => this.seen());
    } else {
      pane.chat = null;
    }
  }

  async #refresh(pane: Pane) {
    const chat = pane.chat;
    if (!chat) return;
    try {
      await chat.refresh(this.#looking(pane));
      const last = chat.messages.at(-1);
      if (last) delete this.#typing[`${chat.server}/${chat.channel}/${last.key}`];
      this.seen();
    } catch (err) {
      this.fail("Couldn't refresh messages", err);
    }
  }

  /** Whether the newest messages in a pane are in front of someone. */
  #looking(pane: Pane) {
    return pane.atPresent && this.shown.includes(pane) && this.tab !== "settings" && inFront();
  }

  /** Marks the channels on screen read, but only if someone is actually looking. */
  seen() {
    for (const pane of this.shown) {
      const { chat, channel } = pane;
      if (!chat || chat.loading || !this.#looking(pane)) continue;
      if (channel?.unread || channel?.mentions) {
        void backend.markRead(chat.server, chat.channel).catch(() => {});
      }
    }
  }

  async jump(server: string, message: Message) {
    this.open(server, message.channel);
    const chat = this.pane.chat;
    if (!chat) return;
    if (chat.loading) await chat.open();
    if (!(await chat.jump(message.id))) {
      this.toast("info", "Not found", "That message isn't in this channel's history.");
    }
  }

  nameOf(key: string, server = this.server): string {
    return (
      (server && everyoneIn(server).find((m) => m.key === key)?.name) ||
      this.people.find((p) => p.key === key)?.name ||
      "Someone"
    );
  }

  /** "You, Liv, bex and 3 others", or up to `most` of them. */
  namesOf(keys: string[], server = this.server, most = 4): string {
    const names = keys.map((k) => (k === this.me?.key ? "You" : this.nameOf(k, server)));
    const more = names.length - most + 1;
    if (more > 1) names.splice(most - 1, more, `${more} others`);
    return inWords(names);
  }

  /**
   * The system tells people who look elsewhere. Those who are here hear it, and see it in the
   * sidebar. Only the main window does this, or it would happen twice. It leaves out what
   * someone looks at in a window of its own.
   */
  #notify(n: Events["notify"]) {
    if (own || windows.front(n.server, n.channel)) return;
    const looking = inFront();
    const here = this.shown.some((p) => p.shows(n.server, n.channel));
    if (here && this.tab !== "settings" && looking) return;
    if (isMuted(n.server, n.channel) && (n.chat || !n.mention)) return;
    this.#play(n.mention || n.chat ? "mention" : "message");
    if (looking) return;

    const server = this.find(n.server);
    const channel = server?.channels.find((c) => c.id === n.channel);
    const title = n.request
      ? `Message request from ${n.name}`
      : n.chat
        ? n.name
        : `${n.name} in ${channel ? `#${channel.name}, ` : ""}${server?.name ?? "a server"}`;
    const place = { server: n.server, channel: n.channel };
    void desktop.tell(place, title, n.channel ? plain(n.text) : `New plan: ${n.text}`);
  }

  toast(tone: Toast["tone"], title: string, text: string, device?: Device, lost = false) {
    const id = nextToast++;
    this.toasts = [...this.toasts.slice(-3), { id, tone, title, text, device, lost }];
    if (!device) setTimeout(() => this.dismiss(id), tone === "error" ? 8000 : 5000);
  }

  dismiss(id: number) {
    const device = this.toasts.find((t) => t.id === id)?.device;
    if (device) this.#know(device);
    this.toasts = this.toasts.filter((t) => t.id !== id);
  }

  fail(title: string, err: unknown) {
    this.toast("error", title, reason(err));
  }

  /** Runs an action and reports failure. Returns whether it worked. */
  async attempt(title: string, action: () => Promise<unknown>): Promise<boolean> {
    try {
      await action();
      return true;
    } catch (err) {
      this.fail(title, err);
      return false;
    }
  }

  #play(sound: Sound) {
    if (this.soundsOn) play(sound);
  }

  setSounds(on: boolean) {
    this.soundsOn = on;
    save("sounds", on);
  }

  /** Joins the voice channel, leaving any other call, and shows its stage with these screens on. */
  async joinCall(server: string, channel: string, screens: string[] = []) {
    this.open(server, channel);
    if (call.status !== "idle" && call.server === server && call.channel === channel) return;
    this.picked = "";
    this.even = false;
    await this.attempt("Couldn't join the call", async () => {
      await call.join(server, channel);
      if (call.server === server && call.channel === channel)
        screens.forEach((id) => call.watch(id));
    });
  }

  async leaveCall() {
    await this.attempt("Couldn't leave the call", () => call.leave());
  }

  get stopLabel() {
    return `Stop sharing ${call.sharing.length > 1 ? `${call.sharing.length} screens` : "your screen"}`;
  }

  stopSharing() {
    for (const id of call.sharing) {
      void this.attempt("Couldn't stop sharing", () => call.stopShare(id));
    }
  }

  toggleCamera() {
    void this.attempt("Couldn't turn on the camera", () => call.setCamera(!call.camera));
  }

  /** The id of someone's camera, or "" if it's off or we hide it. */
  cameraOf({ key, shares }: Participant) {
    const camera = shares.find((s) => s.kind === "camera");
    return camera && !call.hidden.includes(key) ? camera.id : "";
  }

  toggleMute() {
    call.setMuted(!call.muted);
    this.#play(call.muted ? "mute" : "unmute");
  }

  toggleDeafen() {
    call.setDeafened(!call.deafened);
    this.#play(call.deafened ? "mute" : "unmute");
  }
}

/** Also who was removed: what they wrote stays. */
export const everyoneIn = (s: Server) => [...s.members, ...s.removed];

export const mentionsOf = (s: Server) => s.channels.reduce((n, c) => n + c.mentions, 0);

export const app = new App();
