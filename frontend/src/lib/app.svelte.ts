import { reason } from "./reason";
import { Chat } from "./chat.svelte";
import { plain } from "./markdown";
import { backend, call } from "./services";
import { play } from "./sounds";
import { load, save } from "./storage";
import type { ChannelKind, Events, Member, Message, Profile, Server, State } from "./types";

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
  /** True for ourselves, whose chat holds notes that stay on this device. */
  me: boolean;
}

export type Tab = "people" | "servers" | "settings";

export type Dialog =
  | { kind: "add-server"; tab: "create" | "join" }
  | { kind: "invite"; server: string }
  | { kind: "rename-server"; server: string }
  | { kind: "move-server"; server: string }
  | { kind: "leave-server"; server: string }
  | { kind: "channel"; server: string; id: string; name: string; channelKind: ChannelKind }
  | { kind: "delete-channel"; server: string; id: string; name: string }
  | { kind: "delete-message"; server: string; message: Message };

export interface Toast {
  id: number;
  tone: "error" | "info";
  title: string;
  text: string;
  open?: () => void;
}

const TYPING_MS = 6000;
let nextToast = 1;

class App {
  snapshot = $state.raw<State | null>(null);
  loadError = $state("");

  serverId = $state(load("server", ""));
  channelId = $state("");
  /** Where we were in each server. */
  #places: Record<string, string> = load("places", {});

  dialog = $state.raw<Dialog | null>(null);
  toasts = $state.raw<Toast[]>([]);
  tab = $state<Tab>("servers");
  section = $state<SettingsSection>("profile");
  query = $state("");
  /** Set to move the focus to the search field, which then clears it. */
  wantsSearch = $state(false);
  /** In a narrow window: whether the full sidebar covers the chat. */
  drawer = $state(false);
  soundsOn = $state(load("sounds", true));

  chat = $state.raw<Chat | null>(null);
  /** True while the newest message is in view in a focused window. */
  atPresent = $state(true);
  #typing = $state<Record<string, number>>({});
  #autoWatch = "";
  /** Puts a mention in the message box, while there is one on screen. */
  mention: ((member: Member) => void) | null = null;

  /** Servers and private chats. */
  #all = $derived(this.snapshot?.servers ?? []);
  servers = $derived(this.#all.filter((s) => !s.peer));
  /** Private chats, the latest first. */
  chats = $derived(this.#all.filter((s) => s.peer).sort((a, b) => b.latest - a.latest));
  me = $derived(this.snapshot?.me ?? null);
  /** What is open: a server, or a private chat. */
  server = $derived(this.#all.find((s) => s.id === this.serverId) ?? null);
  /**
   * Who we can write to: ourselves first, for notes that stay on this device, then
   * everyone we share a server or a chat with. Online first, then whoever we
   * talked to last, then by name.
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
  /** By public key. People look the same in every server. */
  profiles = $derived.by(() => {
    const all: Record<string, Profile> = {};
    for (const s of this.#all) for (const m of s.members) all[m.key] = m.profile;
    if (this.me) all[this.me.key] = this.me.profile;
    return all;
  });
  channel = $derived(this.server?.channels.find((c) => c.id === this.channelId) ?? null);

  callServer = $derived(this.servers.find((s) => s.id === call.server) ?? null);
  callChannel = $derived(this.callServer?.channels.find((c) => c.id === call.channel) ?? null);
  callPeople = $derived(
    this.callServer?.calls.find((c) => c.channel === call.channel)?.participants ?? [],
  );

  typing = $derived(
    Object.keys(this.#typing)
      .filter((id) => id.startsWith(`${this.serverId}/${this.channelId}/`))
      .map((id) => this.nameOf(id.slice(id.lastIndexOf("/") + 1))),
  );

  async start() {
    backend.on("state", (s) => this.#setState(s));
    backend.on("messages", ({ server, channel }) => {
      if (this.chat?.server === server && this.chat.channel === channel) void this.#refresh();
    });
    backend.on("typing", ({ server, channel, key }) => {
      if (key === this.me?.key) return;
      const id = `${server}/${channel}/${key}`;
      this.#typing[id] = Date.now() + TYPING_MS;
      setTimeout(() => {
        if ((this.#typing[id] ?? 0) <= Date.now()) delete this.#typing[id];
      }, TYPING_MS + 50);
    });
    backend.on("notify", (n) => this.#notify(n));
    await this.reload();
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

    if (!this.server && this.servers.length) this.#enter(this.servers[0].id);
    else if (this.server && !this.channel) this.#enter(this.server.id);
    else if (!this.server) this.#show("", "");

    if (inCall && call.status === "connected" && peopleBefore && this.soundsOn) {
      if (this.callPeople.length > peopleBefore) play("join");
      else if (this.callPeople.length < peopleBefore) play("leave");
    }
    this.#maybeWatch();
  }

  openServer(id: string) {
    this.#showChannels();
    this.#enter(id);
  }

  open(server: string, channel: string) {
    this.#showChannels(this.#all.find((s) => s.id === server)?.peer ? "people" : "");
    this.#show(server, channel);
  }

  /** Opens the private chat with someone, and starts one if there is none yet. */
  async openChat(key: string) {
    const known = this.chats.find((c) => c.peer === key);
    if (known) return this.openChatById(known.id);
    await this.attempt("Couldn't open the chat", async () => {
      const id = await backend.openChat(key);
      if (!this.#all.some((s) => s.id === id)) this.#setState(await backend.getState());
      this.openChatById(id);
    });
  }

  openChatById(id: string) {
    const chat = this.#all.find((s) => s.id === id);
    if (chat?.channels[0]) this.open(id, chat.channels[0].id);
  }

  async acceptChat(id: string) {
    await this.attempt("Couldn't accept", () => backend.acceptChat(id));
  }

  async declineChat(id: string) {
    if (!(await this.attempt("Couldn't decline", () => backend.declineChat(id)))) return;
    if (this.serverId === id) {
      if (this.servers.length) this.#enter(this.servers[0].id);
      else this.#show("", "");
    }
  }

  showTab(tab: Tab) {
    this.tab = tab;
    this.query = "";
    this.seen();
  }

  openSettings(section = this.section) {
    this.section = section;
    this.drawer = false;
    this.showTab("settings");
  }

  search() {
    this.wantsSearch = true;
  }

  /** Leaves the settings for the list where `tab` is, if given. */
  #showChannels(tab: Tab | "" = "") {
    this.drawer = false;
    if (tab && this.tab !== tab) this.showTab(tab);
    else if (this.tab === "settings") this.showTab("servers");
  }

  /** Goes to the channel we last had open in the server. */
  #enter(id: string) {
    const server = this.servers.find((s) => s.id === id);
    if (!server) return;
    const remembered = server.channels.find((c) => c.id === this.#places[id]);
    const first = server.channels.find((c) => c.kind === "text") ?? server.channels[0];
    this.#show(id, (remembered ?? first)?.id ?? "");
  }

  #show(server: string, channel: string) {
    if (server === this.serverId && channel === this.channelId && (this.chat || !channel)) return;
    this.serverId = server;
    this.channelId = channel;
    save("server", server);
    if (channel) save("places", (this.#places = { ...this.#places, [server]: channel }));

    const shown = this.channel;
    if (shown?.kind === "text") {
      this.atPresent = true;
      this.chat = new Chat(server, channel, shown.unread, this.me?.key ?? "");
      void this.chat.open().then(() => this.seen());
    } else {
      this.chat = null;
    }
  }

  async #refresh() {
    const chat = this.chat;
    if (!chat) return;
    try {
      await chat.refresh(this.#looking());
      const last = chat.messages.at(-1);
      if (last) delete this.#typing[`${chat.server}/${chat.channel}/${last.key}`];
      this.seen();
    } catch (err) {
      this.fail("Couldn't refresh messages", err);
    }
  }

  /** Whether the newest messages of the open channel are in front of someone. */
  #looking() {
    return this.atPresent && this.tab !== "settings" && document.hasFocus();
  }

  /** Marks the open channel read, but only if someone is actually looking. */
  seen() {
    const { chat, channel } = this;
    if (!chat || chat.loading || !this.#looking()) return;
    if (channel?.unread || channel?.mentions) {
      void backend.markRead(chat.server, chat.channel).catch(() => {});
    }
  }

  async jump(server: string, message: Message) {
    this.open(server, message.channel);
    const chat = this.chat;
    if (!chat) return;
    if (chat.loading) await chat.open();
    if (!(await chat.jump(message.id))) {
      this.toast("info", "Not found", "That message isn't in this channel's history.");
    }
  }

  nameOf(key: string, server = this.server): string {
    return (
      server?.members.find((m) => m.key === key)?.name ??
      this.people.find((p) => p.key === key)?.name ??
      "Someone"
    );
  }

  #notify(n: Events["notify"]) {
    const here = n.server === this.serverId && n.channel === this.channelId;
    if (here && this.tab !== "settings" && document.hasFocus()) return;
    if (this.soundsOn) play(n.mention || n.chat ? "mention" : "message");
    if (n.chat) {
      const title = n.request ? `Message request from ${n.name}` : n.name;
      this.toast("info", title, plain(n.text), () => this.open(n.server, n.channel));
      return;
    }
    if (!n.mention) return;
    const server = this.servers.find((s) => s.id === n.server);
    const channel = server?.channels.find((c) => c.id === n.channel);
    this.toast("info", `${n.name} in #${channel?.name ?? "a channel"}`, plain(n.text), () =>
      this.open(n.server, n.channel),
    );
  }

  toast(tone: Toast["tone"], title: string, text: string, open?: () => void) {
    const id = nextToast++;
    this.toasts = [...this.toasts.slice(-3), { id, tone, title, text, open }];
    setTimeout(() => this.dismiss(id), tone === "error" ? 8000 : 5000);
  }

  dismiss(id: number) {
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

  setSounds(on: boolean) {
    this.soundsOn = on;
    save("sounds", on);
  }

  /** Joins the voice channel, leaving any other call, and shows its stage. */
  async joinCall(server: string, channel: string) {
    this.open(server, channel);
    if (call.status !== "idle" && call.server === server && call.channel === channel) return;
    this.#autoWatch = `${server}/${channel}`;
    await this.attempt("Couldn't join the call", () => call.join(server, channel));
    this.#maybeWatch();
  }

  async leaveCall() {
    this.#autoWatch = "";
    await this.attempt("Couldn't leave the call", () => call.leave());
  }

  /** Screens are opt-in. The one exception: a call we join with a single share. */
  #maybeWatch() {
    if (!this.#autoWatch || call.status !== "connected") return;
    if (this.#autoWatch !== `${call.server}/${call.channel}`) return;
    if (!this.callPeople.some((p) => p.key === this.me?.key)) return;
    this.#autoWatch = "";
    const screens = this.callPeople
      .filter((p) => p.key !== this.me?.key)
      .flatMap((p) => p.shares.filter((s) => s.kind === "screen"));
    if (screens.length === 1) call.watch(screens[0].id);
  }

  get stopLabel() {
    return `Stop sharing ${call.sharing.length > 1 ? `${call.sharing.length} screens` : "your screen"}`;
  }

  stopSharing() {
    for (const id of call.sharing) {
      void this.attempt("Couldn't stop sharing", () => call.stopShare(id));
    }
  }

  toggleMute() {
    call.setMuted(!call.muted);
    if (this.soundsOn) play(call.muted ? "mute" : "unmute");
  }

  toggleDeafen() {
    call.setDeafened(!call.deafened);
    if (this.soundsOn) play(call.deafened ? "mute" : "unmute");
  }
}

export const mentionsOf = (s: Server) => s.channels.reduce((n, c) => n + c.mentions, 0);

export const app = new App();
