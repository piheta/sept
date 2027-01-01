/**
 * The contract between the UI and the rest of the app.
 *
 * Data shapes mirror the JSON produced by internal/app in Go. `key` is always a
 * person's id, the only stable identity, as names can repeat. It comes from their 12
 * words, or is the public key of their first device. `device` is that of the one they use.
 */

export type ChannelKind = "text" | "voice";

/** What people show of themselves. Parts they didn't set are empty. */
export interface Profile {
  /** Show these with ProfilePicture. A GIF has its own id after a dot. */
  picture: string;
  background: string;
  /** Formatted like a message. */
  about: string;
}

export interface Me {
  key: string;
  device: string;
  name: string;
  profile: Profile;
  /** All of ours that are in use, the first one first. */
  devices: Device[];
  /** Another one of ours removed this one, which can't do anything any more. */
  removed: boolean;
}

export interface Device {
  key: string;
  name: string;
  /** The one that added it, or our id if our words did, or "" for the first. */
  by: string;
}

/** `others` tells whether some links to the server that this device made before still work. */
export interface Invite {
  link: string;
  others: boolean;
}

/** What a chat shows of an invite. Until the node it leads to was asked, that's only where it is. */
export interface InviteCard {
  /** The server's, without its access token. */
  node: string;
  /** The server's as well, or "". */
  id: string;
  name: string;
  /** For `pictureUrl`, or "". */
  icon: string;
  /** "ended" if it doesn't work any more, and "away" if the node can't be reached. */
  problem: "" | "ended" | "away";
}

export interface Channel {
  id: string;
  name: string;
  kind: ChannelKind;
  /** The roles that can write there, next to the owner, or null for everyone. */
  write: string[] | null;
  unread: number;
  mentions: number;
}

/** The owner makes roles and gives them to people. What someone may do adds up over theirs. */
export interface Role {
  /** "" for a new one. */
  id: string;
  name: string;
  /** One of the `colours` in roles.ts. */
  colour: string;
  /** Which of the `rights` in roles.ts it gives, and maybe others that newer versions know. */
  can: string[];
}

export interface Member {
  key: string;
  name: string;
  profile: Profile;
  online: boolean;
  owner: boolean;
  /** The ids of their roles. */
  roles: string[];
}

/**
 * One published microphone, screen or camera. `id` is what you pass to `watch`. A small one is the
 * camera once more, which the call shows in its place if our line is too slow for that.
 */
export interface Share {
  id: string;
  kind: "mic" | "screen" | "camera" | "small";
}

export interface Participant {
  /** The id of the camera they show large, "all" if everyone's have the same size, or "". */
  view: string;
  /** The sharpest picture of a camera that their line takes, or "" for any. */
  most: "" | "medium" | "small";
  /** Unique per connection; `key` identifies the person. */
  session: string;
  key: string;
  device: string;
  muted: boolean;
  deafened: boolean;
  shares: Share[];
}

export interface Call {
  channel: string;
  participants: Participant[];
}

/** Something that people do together. */
export interface Plan {
  /** "" for a new one. */
  id: string;
  /** Who made it, and can change it. */
  key: string;
  name: string;
  /** A day, as 2027-01-16, or a moment, as an ISO date with a time. */
  start: string;
  /** The last day, if there are several, or "". */
  end: string;
  /** The voice channel that it's in, or "". */
  channel: string;
  /** Who is coming. Whoever said so first comes first. */
  going: string[];
}

/** A server, or a private chat with one person, which has no name and one text channel. */
export interface Server {
  id: string;
  /** Empty for a private chat. */
  name: string;
  /** For a private chat the key of the other person, otherwise "". */
  peer: string;
  /** A private chat that the other person started, and we haven't answered. */
  request: boolean;
  /** The node they use for a private chat, if we don't and haven't accepted that, or "". */
  asks: string;
  /** When the newest message of a private chat was sent, or 0. */
  latest: number;
  /** Address of the node this server is on, without its access token. */
  node: string;
  /** What it shows of itself, like a Profile. */
  icon: string;
  background: string;
  about: string;
  /** When it was made, or 0 if we can't tell yet. */
  since: number;
  /** Those to come, the next one first. */
  plans: Plan[];
  /** The messages that someone pinned, the latest first. */
  pinned: Message[];
  /** True when we created it, and so may change anything. */
  owner: boolean;
  /** True while connected to the node. */
  online: boolean;
  /** Why the node doesn't let us in, or "". */
  refused: string;
  /** Why we aren't in it any more: the owner removed us, or gave it a new key that we didn't get. */
  out: "" | "removed" | "key";
  channels: Channel[];
  roles: Role[];
  members: Member[];
  /** Who the owner removed. */
  removed: Member[];
  calls: Call[];
}

export interface State {
  /** Null until the user has picked a name. */
  me: Me | null;
  servers: Server[];
  /** Addresses of our own nodes, without access tokens. New servers go on the first that works. */
  nodes: string[];
  /** Sept's nodes, for everyone. New servers go there if none of ours works. */
  official: string[];
  /** Whether new servers may only go on our own nodes. */
  onlyOwn: boolean;
}

export interface Reaction {
  /** A unicode emoji, or an emote name such as "KEKW". */
  emote: string;
  keys: string[];
}

export interface Quote {
  id: string;
  key: string;
  name: string;
  /** Empty when the original was deleted or has not arrived yet. */
  text: string;
}

export interface SharedFile {
  /** Hash of the contents as they were sent. */
  id: string;
  name: string;
  /** Claimed by the sender, such as "image/png". Use `kindOf` to decide what to do with it. */
  type: string;
  size: number;
  /** 0 unless the sender could show it as a picture or video. */
  width: number;
  height: number;
}

export interface Message {
  id: string;
  channel: string;
  key: string;
  name: string;
  /** Where it's shown, in Unix milliseconds: when it was sent, or when it came if that was much later. */
  sentAt: number;
  /** The date that it has then, or 0. */
  from: number;
  /** When it was, or 0. */
  edited: number;
  /** Ours, and not handed to the node yet (we are offline). */
  pending: boolean;
  /** Markdown subset plus :emote: names and @[name](key) mentions. Never HTML. Can be empty next to files. */
  text: string;
  reply: Quote | null;
  reactions: Reaction[];
  files: SharedFile[];
}

/** What the app knows about newer releases of itself. */
export interface UpdateStatus {
  /** This version. Empty in builds that aren't releases, which don't update. */
  current: string;
  /** The newer version, or "". */
  next: string;
  /** "ready" means that it waits until the app quits. */
  stage: "" | "checking" | "downloading" | "ready";
  /** True if the app can't replace itself where it is now. */
  fixed: boolean;
  /** A version that didn't work here, or "". */
  failed: string;
  /** Whether this version started for the first time after an update. */
  updated: boolean;
}

/** A channel, or the one channel of a private chat. Without a channel, a server's page. */
export interface Place {
  server: string;
  channel: string;
}

/** A chat that has a window of its own, and whether someone looks at it there. */
export type OwnWindow = Place & { front: boolean };

/** What the system lets Sept do outside its window. */
export interface DesktopStatus {
  /** False while the system doesn't let us notify. */
  notifies: boolean;
  /** False if it has no menu bar or tray to put our icon in, so that we can't keep running. */
  tray: boolean;
  /** Runs on when the window closes. */
  keeps: boolean;
  atLogin: boolean;
}

export interface Events {
  /** Full snapshot, sent whenever anything in it changes. */
  state: State;
  /** Messages in a channel were added, edited, removed or synced: refetch. */
  messages: { server: string; channel: string };
  /** Someone else wrote a new message, or without a channel made a plan. Not sent for history being synced. */
  notify: {
    server: string;
    channel: string;
    name: string;
    text: string;
    mention: boolean;
    /** In a private chat, and one we haven't answered. */
    chat: boolean;
    request: boolean;
  };
  typing: { server: string; channel: string; key: string };
  /** The picture of a screen that `lookAt` asked for, a JPEG in base64, and when it was made. */
  still: { server: string; screen: string; picture: string; at: number };
  /**
   * How adding a device goes on. `asks` is what someone has to agree to: the name of the new
   * device, or on that one, who it becomes. In the end it's `done`, or there is a `reason`.
   */
  link: { asks: string; done: boolean; reason: string };
  /** How many bytes of a file have been fetched so far. */
  file: { id: string; done: number };
  update: UpdateStatus;
  /** An update waits, and nobody is around. The page knows whether something is unsaved. */
  idle: null;
  /** Someone clicked a notification about this place. The window is in front by then. */
  open: Place;
  /** The main window closed, and Sept keeps running. */
  closed: null;
  /** The chats that have a window of their own now. */
  windows: OwnWindow[];
  /** Someone closes the window of this chat, and something in it would be lost. */
  leaving: Place;
  /** A shortcut that someone pressed in another window, for the main one. */
  keys: string;
}

export interface Backend {
  getState(): Promise<State>;
  setName(name: string): Promise<void>;
  /** Twelve words for someone new. They are kept nowhere. */
  newWords(): Promise<string>;
  /** In place of a first `setName`, for someone with words. With `back`, they had them before. */
  setUp(name: string, words: string, back: boolean): Promise<void>;
  setAbout(text: string): Promise<void>;
  /** Takes a JPEG from `shrink` and the GIF it was made of, if any. Null removes the picture. */
  setPicture(part: "picture" | "background", picture: Blob | null, gif?: File): Promise<void>;
  /** Where to show a picture of a profile, a server or an invite from. */
  pictureUrl(id: string): string;
  /** Gets a GIF, which can take a while, and returns an address that stays valid. */
  fetchGif(id: string): Promise<string>;

  /** Returns a code that adds a device to ours. It works for ten minutes. */
  offerLink(): Promise<string>;
  /** Makes this device one of those of whoever shows the code. It has to be new. */
  linkTo(code: string): Promise<void>;
  /** Agrees to what the other device `asks`. */
  acceptLink(): Promise<void>;
  cancelLink(): Promise<void>;
  /** By their keys. What was written on them stays. */
  removeDevices(devices: string[]): Promise<void>;
  /** Deletes everything on this device, and opens Sept again as if it was new. */
  erase(): Promise<void>;

  /** `address` is host[:port] or token@host[:port]. Fails if the node can't be used. */
  addNode(address: string): Promise<void>;
  removeNode(node: string): Promise<void>;
  /** Makes it the first one. */
  preferNode(node: string): Promise<void>;
  onlyOwnNodes(on: boolean): Promise<void>;

  /** Both return the server's id. */
  createServer(name: string): Promise<string>;
  /** Also takes members to a server that moved without them. */
  joinServer(invite: string): Promise<string>;
  /** Puts it on another one of our nodes. Owner only. */
  moveServer(server: string, node: string): Promise<void>;
  /** Gives it a new key. Everyone gets that but those in `without`: they are removed. Owner only. */
  newKey(server: string, without: string[]): Promise<void>;
  leaveServer(server: string): Promise<void>;
  /** Takes a role that allows it, unless we are the owner. So do the next two. */
  editServer(server: string, name: string, about: string): Promise<void>;
  /** Like `setPicture`. */
  setServerPicture(
    server: string,
    part: "icon" | "background",
    picture: Blob | null,
    gif?: File,
  ): Promise<void>;
  /** Puts the server's channels in this order, for everyone. */
  arrangeChannels(server: string, order: string[]): Promise<void>;
  /** Pass an empty id to create. Returns the role's id. Owner only, like all that is about roles. */
  saveRole(server: string, role: Role): Promise<string>;
  deleteRole(server: string, id: string): Promise<void>;
  /** Gives someone a role, or takes it from them. */
  giveRole(server: string, person: string, id: string, on: boolean): Promise<void>;
  arrangeRoles(server: string, order: string[]): Promise<void>;
  /** Returns a link that works for a week. With `alone`, those that this device made before end. */
  invite(server: string, alone: boolean): Promise<Invite>;
  /**
   * What to show of an invite. Without `ask`, it only asks for that if the invite waits on the node of
   * the server or chat that it was written in, which is "" for a text that isn't a message.
   */
  readInvite(server: string, link: string, ask: boolean): Promise<InviteCard>;

  /**
   * Returns the id of the private chat with someone, starting one if needed. Only
   * for people we share a server with. They hear of it once we write something.
   */
  openChat(key: string): Promise<string>;
  acceptChat(chat: string): Promise<void>;
  /** Forgets the request, and ignores its sender until we write to them. */
  declineChat(chat: string): Promise<void>;

  /** Pass an empty id to create. Returns the channel id. Takes a role that allows it, as `editServer` does. */
  saveChannel(
    server: string,
    id: string,
    name: string,
    kind: ChannelKind,
    write: Channel["write"],
  ): Promise<string>;
  deleteChannel(server: string, id: string): Promise<void>;

  /** Oldest first. `before` is a message id, or "" for the newest page. */
  messages(server: string, channel: string, before: string, limit: number): Promise<Message[]>;
  /** `files` are ids from `upload`. */
  send(
    server: string,
    channel: string,
    text: string,
    replyTo: string,
    files: string[],
  ): Promise<void>;
  /**
   * Hands a file to the node, sealed. It only becomes visible to others through `send`.
   * Without a server it stays on this device, for `setPicture`.
   */
  upload(
    server: string,
    file: File,
    size: { width: number; height: number },
    onprogress: (done: number) => void,
    signal: AbortSignal,
  ): Promise<string>;
  /** Forgets an upload that won't be sent. */
  dropUpload(id: string): void;
  /**
   * Gets a message's nth file and returns an address to show it from. Revoke it after use. Also
   * tells how many pixels a picture really has, or 0 if it can't be shown. If someone clicked on it,
   * others are asked for what the node lost.
   */
  fetchFile(
    server: string,
    message: string,
    index: number,
    file: SharedFile,
    wanted: boolean,
  ): Promise<{ url: string; pixels: number }>;
  /** Asks where to save a copy. Resolves quietly if the user cancels. */
  saveFile(server: string, message: string, index: number): Promise<void>;
  edit(server: string, id: string, text: string): Promise<void>;
  /** One of ours, or with a role that allows it, anyone's. */
  remove(server: string, id: string): Promise<void>;
  react(server: string, id: string, emote: string, on: boolean): Promise<void>;
  /** Shows a message on the server's page, for everyone, or takes it off again. */
  pin(server: string, id: string, on: boolean): Promise<void>;
  /** Makes a plan, or changes one of ours. `react` with "going" says who is coming, and `remove` takes it back. */
  savePlan(server: string, plan: Plan): Promise<void>;
  markRead(server: string, channel: string): Promise<void>;
  typing(server: string, channel: string): Promise<void>;
  /** Asks for the small picture of a screen that we don't watch. If there is one, it comes as an event. */
  lookAt(server: string, screen: string): Promise<void>;
  /** Newest first, across every text channel of the server. */
  search(server: string, query: string): Promise<Message[]>;

  desktopStatus(): Promise<DesktopStatus>;
  /** Asks the system to let us notify, and returns its answer. */
  allowNotifications(): Promise<boolean>;
  /** Shows a notification without a sound. Fails where the system doesn't let us. */
  notify(place: Place, title: string, text: string): Promise<void>;
  /** The number on Sept's icon. */
  setUnread(count: number): Promise<void>;
  keepRunning(on: boolean): Promise<void>;
  startAtLogin(on: boolean): Promise<void>;
  /** Shows or hides the three buttons in the top left of a Mac's window. */
  showButtons(on: boolean): Promise<void>;
  /** Keeps the windows of screens on top of everything else. */
  keepOnTop(on: boolean): Promise<void>;
  /** For a press in such a window on Windows: moves it, or resizes it at an edge such as "se". */
  movePopout(edge: string): Promise<void>;
  /** Has such windows take on the shape of their picture, after that changed. */
  shapePopouts(): Promise<void>;
  /** Whether the page rounds the corners of its window, which is see-through from then on. */
  roundCorners(): Promise<boolean>;

  /** Opens a chat in a window of its own, or brings that to the front. `at` is a point in this one. */
  openChatWindow(place: Place, title: string, at: { x: number; y: number } | null): Promise<void>;
  /** The chats that have one. */
  chatWindows(): Promise<OwnWindow[]>;
  /** Closes it as someone would, so its page may ask first. */
  closeChatWindow(place: Place): Promise<void>;
  /** Says whether someone looks at a chat in its window. */
  chatInFront(place: Place, on: boolean): Promise<void>;
  /** Says whether closing the window of a chat would lose something. Then its page gets to ask. */
  holdChat(place: Place, on: boolean): Promise<void>;
  /** The title of the window that this page is in. */
  nameWindow(title: string): Promise<void>;
  /** Shows a place in the main window. */
  openInMain(place: Place): Promise<void>;
  /** Runs a shortcut in the main window, and brings that to the front if asked. */
  pressInMain(keys: string, show: boolean): Promise<void>;

  /** Says that the page is up. After an update, that shows that the new version works. */
  pageShown(): Promise<UpdateStatus>;
  /** Looks for a newer version and downloads it. */
  checkUpdate(): Promise<void>;
  /** Closes the app and opens the new version. */
  restartUpdate(): Promise<void>;

  /** Returns an unsubscribe function. */
  on<K extends keyof Events>(event: K, handler: (data: Events[K]) => void): () => void;
}

export type CallStatus = "idle" | "connecting" | "connected" | "reconnecting";
export type ShareQuality = "text" | "balanced" | "motion";

export interface AudioSettings {
  input: string;
  output: string;
  /** Not audio, but chosen in the same place. */
  camera: string;
  noiseSuppression: boolean;
  echoCancellation: boolean;
  autoGain: boolean;
}

export interface CallStats {
  /** Round trip to the node, in ms. */
  rtt: number;
  /** In kbit/s. */
  up: number;
  down: number;
  /** Percentage of sound and video that gets lost, whichever way is worse. */
  loss: number;
  /** What keeps our shared screens from being sent in full quality, if anything. */
  held: "" | "upload" | "computer";
}

/**
 * The voice call. Every readonly field is reactive ($state), so components can
 * use them directly. There is at most one call at a time.
 */
export interface CallEngine {
  readonly status: CallStatus;
  readonly server: string;
  readonly channel: string;
  /** Last problem in words a person can act on, or "". */
  readonly error: string;

  readonly muted: boolean;
  readonly deafened: boolean;
  /** By participant session, including our own. */
  readonly speaking: Record<string, boolean>;
  /** Playing screens and cameras by share id, our own included. */
  readonly streams: Record<string, MediaStream>;
  /** Ids of other people's screens and cameras we asked to receive. */
  readonly watching: string[];
  /** The screen that we only look at while the pointer rests on it, or "". See glance. */
  readonly glancing: string;
  /**
   * Whose cameras we don't receive for as long as the call lasts, because someone hid them
   * here or our line is too slow for them.
   */
  readonly hidden: string[];
  /** Ids of the screens we are sharing. */
  readonly sharing: string[];
  /** Whether our camera is on, or about to be. */
  readonly camera: boolean;
  readonly stats: CallStats;

  join(server: string, channel: string): Promise<void>;
  leave(): Promise<void>;
  setMuted(muted: boolean): void;
  setDeafened(deafened: boolean): void;

  /** Opens the system picker. Resolves quietly if the user cancels. */
  share(quality: ShareQuality): Promise<void>;
  stopShare(id: string): Promise<void>;
  /** Off at the start of every call. What goes wrong ends up in `error`. */
  setCamera(on: boolean): Promise<void>;
  /**
   * Gets a screen for as long as the pointer rests on it, without its sound. There is one at a time,
   * and "" ends it. A click watches it, and what is here already stays.
   */
  glance(id: string): void;
  watch(id: string): void;
  unwatch(id: string): void;
  hideCamera(key: string, hide: boolean): void;
  /** Says which cameras we show large, so that they are sent sharper. See Participant. */
  setView(view: string): void;

  /** 0 to 2, where 1 is normal. Remembered per person, for their voice and their screens apart. */
  volume(key: string, of: Share["kind"]): number;
  setVolume(key: string, of: Share["kind"], volume: number): void;

  readonly audio: AudioSettings;
  setAudio(settings: Partial<AudioSettings>): Promise<void>;
  devices(): Promise<Record<"inputs" | "outputs" | "cameras", MediaDeviceInfo[]>>;

  dismissError(): void;
}
