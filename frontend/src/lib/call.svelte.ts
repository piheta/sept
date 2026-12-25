import { Events as Wails } from "@wailsio/runtime";
import * as App from "../../bindings/github.com/piheta/sept/internal/app/app";
import type { CallEvent } from "../../bindings/github.com/piheta/sept/internal/app/models";
import { backend } from "./backend";
import { Peer, type Host } from "./direct";
import type { KeyMessage, TransformOptions } from "./e2ee.worker";
import E2EEWorker from "./e2ee.worker?worker";
import {
  askAgain,
  cameraQuality,
  feed,
  limit,
  newSlot,
  preferCodecs,
  QUALITY,
  queue,
  startFast,
  tuneSound,
  type Incoming,
  type Quality,
  type Slot,
} from "./media";
import { Player } from "./player";
import type {
  AudioSettings,
  CallEngine,
  CallStats,
  CallStatus,
  Participant,
  Share,
  ShareQuality,
  State,
} from "./types";

// Not in TypeScript's DOM library yet.
declare const RTCRtpScriptTransform: new (
  worker: Worker,
  options: TransformOptions,
  transfer: Transferable[],
) => RTCRtpScriptTransform;
type Transformable = { transform: RTCRtpScriptTransform | null };

const REPLY_TIMEOUT = 15_000;
const REWATCH_FOR = 45_000;
/** How long sound may take to get through to the node. */
const REACH_TIMEOUT = 12_000;

/** A line is too slow if this much of what is sent to us is missing, in percent, */
const MISSING = 15;
/** and a screen shows fewer pictures than this in a second. Repeats make up for other loss. */
const PICTURES = 3;

/** With this many others in a call, direct connections are still a good idea. */
const MOST_DIRECT = 3;
/** How long the next way for sound and video runs along before anyone listens to it. */
const SWITCH = 1_000;

const NO_STATS: CallStats = { rtt: 0, up: 0, down: 0, loss: 0, held: "" };

/** A screen we share. */
interface Screen {
  stream: MediaStream;
  quality: ShareQuality;
  /** The share's id, or empty while it isn't published. */
  id: string;
}

/** Our camera, from the click that turns it on until it's off. */
interface Camera {
  /** Null until it opens. */
  track: MediaStreamTrack | null;
  /** The share's id, or empty while it isn't published. */
  id: string;
}

const OLD_NODE =
  "This server's node is too old for cameras. Whoever runs it has to update it first.";

/** Totals of every connection at some moment. */
interface Traffic {
  at: number;
  totals: Map<RTCPeerConnection, { up: number; down: number; received: number; lost: number }>;
}

const keyName = (share: string, kind: string) => `${share}/${kind}`;

function load<T extends object>(name: string, fallback: T): T {
  try {
    return { ...fallback, ...JSON.parse(localStorage.getItem(name) ?? "{}") };
  } catch {
    return fallback;
  }
}

const save = (name: string, value: unknown) => localStorage.setItem(name, JSON.stringify(value));

/** Turns errors from Go and from the browser into one line of text. */
function explain(error: unknown): string {
  const text = error instanceof Error ? error.message : String(error);
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** Why a camera didn't turn on, in words a person can act on. */
function explainCamera(error: unknown): string {
  switch ((error as DOMException).name) {
    case "NotAllowedError":
      return "Sept isn't allowed to use the camera. You can allow it in your system's privacy settings.";
    case "NotFoundError":
    case "OverconstrainedError":
      return "No camera was found.";
    case "NotReadableError":
    case "AbortError":
      return "The camera didn't start. Another app may be using it.";
  }
  return `Couldn't turn on the camera: ${explain(error)}`;
}

/** Opens the chosen camera, or any other if that one is gone. */
async function openCamera(chosen: string): Promise<MediaStreamTrack> {
  const video = { width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 30 } };
  const open = async (deviceId?: ConstrainDOMString) =>
    (
      await navigator.mediaDevices.getUserMedia({ video: { ...video, deviceId } })
    ).getVideoTracks()[0];
  if (!chosen) return open();
  // Not "ideal": then a sharper camera would win over the chosen one.
  return open({ exact: chosen }).catch((error) => {
    if ((error as DOMException).name !== "OverconstrainedError") throw error;
    return open();
  });
}

/** Where a volume is kept. Voices have no suffix, as they were first. */
const volumeId = (key: string, of: Share["kind"]) => (of === "mic" ? key : `${key}/${of}`);

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** Waits until a worker runs. Before that, WebKit sends sound as it is, without encryption. */
const started = (worker: Worker) =>
  new Promise<Worker>((resolve, reject) => {
    worker.onmessage = () => resolve(worker);
    worker.onerror = () => reject(new Error("Encryption didn't start. Try again."));
  });

/** Resolves once media can get through. Signaling takes another way, so it proves nothing. */
function reached(pc: RTCPeerConnection): Promise<void> {
  return new Promise((resolve, reject) => {
    const check = () => {
      if (pc.connectionState === "connected") settle(resolve);
      else if (["failed", "closed"].includes(pc.connectionState)) fail();
    };
    const fail = () =>
      settle(() =>
        reject(
          new Error(
            "Sound and video can't get through to this server's node, though chat can. Whoever runs the node has to open its ports for calls.",
          ),
        ),
      );
    const timer = setTimeout(fail, REACH_TIMEOUT);
    const settle = (then: () => void) => {
      clearTimeout(timer);
      pc.removeEventListener("connectionstatechange", check);
      then();
    };
    pc.addEventListener("connectionstatechange", check);
    check();
  });
}

class Call implements CallEngine {
  status = $state<CallStatus>("idle");
  server = $state("");
  channel = $state("");
  error = $state("");
  muted = $state(false);
  deafened = $state(false);
  speaking = $state<Record<string, boolean>>({});
  streams = $state.raw<Record<string, MediaStream>>({});
  watching = $state<string[]>([]);
  sharing = $state<string[]>([]);
  stats = $state<CallStats>(NO_STATS);
  direct = $state(false);
  audio = $state<AudioSettings>(
    load("sept.audio", {
      input: "",
      output: "",
      noiseSuppression: true,
      echoCancellation: true,
      autoGain: true,
      camera: "",
    }),
  );

  #state: State = {
    me: null,
    servers: [],
    direct: false,
    nodes: [],
    official: [],
    onlyOwn: false,
  };
  #volumes = $state(load<Record<string, number>>("sept.volumes", {}));
  #mutedBeforeDeafen = false;

  #worker: Worker | null = null;
  /** Where to tell the transform of a line that it needs another key. */
  #transforms = new Map<RTCRtpSender | RTCRtpReceiver, MessagePort>();
  #context: AudioContext | null = null;
  #mediaKey: CryptoKey | null = null;
  #keyed = new Set<string>();

  #mic: MediaStreamTrack | null = null;
  /** The microphone that we should have used when the devices last changed, see #followMic. */
  #wanted = "";
  /** Everything being captured. It stays here until it stops, also while reconnecting. */
  #screens = new Set<Screen>();
  #camera = $state.raw<Camera | null>(null);
  /**
   * The same as `watching`, for ourselves. A tile that goes away stops its camera, and Svelte
   * shows it `watching` from before: after a call, that would bring the whole list back.
   */
  #watched: string[] = [];
  /** What we tell the others about their cameras, see setView. */
  #view = "";
  /** The first is for the microphone. */
  #slots: Slot[] = [];

  /** Our connections to the node, if it's there. */
  #pub: RTCPeerConnection | null = null;
  #sub: RTCPeerConnection | null = null;
  /** Whether sound and video get through to it. */
  #onNode = false;
  /** Whether it gets ours at the moment. */
  #toNode = true;
  #incoming = new Map<string, Incoming[]>();
  #answered: { resolve: (sdp: string) => void; reject: (reason: Error) => void } | null = null;
  #joined: { resolve: (node: boolean) => void; reject: (reason: Error) => void } | null = null;

  /** Direct connections to others in the call, by their key. */
  #peers = new Map<string, Peer>();
  /** Whether everyone can do without the node, and since when that is so. */
  #allDirect = false;
  /** Set while we move to the node, see `leaveDirect`. */
  #leaving = false;
  #since = -Infinity;

  #offering = queue();
  #answering = queue();
  #requesting = queue();
  /** Publishes our camera or takes it back, one after the other: there can only be one. */
  #filming = queue();

  /** Increases whenever a call starts or ends, so late async work can tell it is stale. */
  #generation = 0;
  /** The generation that is trying to get back to the node. */
  #returning = 0;
  #timers: number[] = [];
  /** People whose screens we were watching when the connection dropped. */
  #rewatch = new Set<string>();

  constructor() {
    backend.on("state", (state) => this.#update(state));
    void backend.getState().then((state) => this.#update(state));
    Wails.On("call", ({ data }) => this.#event(data));
    const following = queue();
    navigator.mediaDevices?.addEventListener(
      "devicechange",
      () => void following(() => this.#followMic()),
    );
  }

  // --- Joining and leaving ---

  /** Enters a call, and leaves any other. For the node, CallJoin does both. */
  async join(server: string, channel: string) {
    if (this.status !== "idle" && this.server === server && this.channel === channel) return;
    this.error = "";
    if (typeof RTCRtpScriptTransform === "undefined" || typeof RTCPeerConnection === "undefined") {
      this.error =
        "This system's web view can't make encrypted calls. Updating the system may help.";
      return;
    }
    this.#end();
    const generation = this.#generation;
    this.status = "connecting";
    this.server = server;
    this.channel = channel;
    try {
      // From another call it's still on: turning it off and on again can take a while.
      if (this.#mic?.readyState !== "live") await this.#openMic();
      if (generation !== this.#generation) return;
      const worker = this.#worker ?? (await started(new E2EEWorker()));
      if (generation !== this.#generation) return;
      this.#worker = worker;
      this.#context ??= new AudioContext();
      void this.#context.resume();
      await this.#connect(generation);
    } catch (error) {
      if (generation === this.#generation) await this.#fail(explain(error));
    }
  }

  async leave() {
    const active = this.status !== "idle";
    this.#end();
    this.#mic?.stop();
    this.#mic = null;
    this.#wanted = "";
    void this.#context?.suspend(); // or a Mac wouldn't fall asleep any more
    this.status = "idle";
    this.server = this.channel = "";
    if (active) await App.CallLeave().catch(() => {});
  }

  /** Ends the call in the page, but keeps the microphone and the sound output on for the next. */
  #end() {
    this.#generation++;
    this.#camera?.track?.stop();
    this.#camera = null;
    this.#disconnect();
    for (const { stream } of this.#screens) for (const track of stream.getTracks()) track.stop();
    this.#screens.clear();
    this.#rewatch.clear();
  }

  async #fail(reason: string) {
    await this.leave();
    this.error = reason;
  }

  async #connect(generation: number) {
    const stale = () => generation !== this.#generation;
    const key = App.CallJoin(this.server, this.channel);
    const node = await this.#enter(() => key);
    if (stale()) return;
    if (node) this.#open(); // at once, or we miss the first offer
    const bytes = Uint8Array.from(atob(await key), (c) => c.charCodeAt(0));
    const mediaKey = await crypto.subtle.importKey("raw", bytes, "HKDF", false, ["deriveBits"]);
    if (stale()) return;
    this.#mediaKey = mediaKey;
    // Our key is part of those for sound and video, so the state has to be there.
    if (!this.#me) this.#state = await backend.getState();
    // The first screen and the camera get their id and keys in advance, as they're likely.
    this.#slots = [newSlot("mic"), newSlot("screen"), newSlot("camera")];
    for (const { id } of this.#slots) await this.#learnKey(id, this.#me);
    if (stale()) return;
    await this.#publish("mic", null, this.#mic);
    if (stale()) return;
    if (this.#pub) {
      await reached(this.#pub);
      if (stale()) return;
      this.#reached();
    }
    this.status = "connected";
    if (!node) void this.#return();
    this.#sendStatus();
    this.#timers.push(
      window.setInterval(() => void this.#measureLevels(), 200),
      window.setInterval(() => void this.#measureTraffic(), 2000),
      window.setInterval(() => this.#tick(), 500),
    );
    void this.#measureTraffic(); // the baseline for the first interval
    this.#update(this.#state); // connects directly where that's possible
    const screens = [...this.#screens]; // those added from here on publish themselves
    if (this.#camera?.track) await this.#publishCamera(this.#camera);
    if (stale()) return;
    for (const screen of screens) {
      await this.#publishScreen(screen);
      if (stale()) return;
    }
  }

  /** Joins the call. Tells whether that was on the node, or only among direct connections. */
  #enter(join: () => Promise<unknown>) {
    return new Promise<boolean>((resolve, reject) => {
      const timer = setTimeout(
        () => this.#joined?.reject(new Error("The node didn't answer. Try again.")),
        REPLY_TIMEOUT,
      );
      const settle = () => {
        clearTimeout(timer);
        this.#joined = null;
      };
      this.#joined = {
        resolve: (node) => (settle(), resolve(node)),
        reject: (reason) => (settle(), reject(reason)),
      };
      join().catch((error) => this.#joined?.reject(error));
    });
  }

  /** Makes new connections to the node. They start working when something is published. */
  #open() {
    this.#pub = new RTCPeerConnection();
    this.#sub = new RTCPeerConnection();
    this.#sub.ontrack = (event) => this.#receive(event);
  }

  #reached() {
    this.#onNode = true;
    for (const pc of [this.#pub!, this.#sub!]) {
      let timer: ReturnType<typeof setTimeout>;
      const check = () => {
        clearTimeout(timer);
        if (pc.connectionState === "failed") this.#nodeGone();
        // Over TCP, a connection that goes nowhere never fails by itself.
        if (pc.connectionState === "connecting") timer = setTimeout(late, REACH_TIMEOUT);
      };
      const late = () => pc.connectionState === "connecting" && this.#nodeGone();
      pc.onconnectionstatechange = check;
      check();
    }
  }

  /** The call goes on without the node if we are directly connected to someone. */
  #nodeGone() {
    const live = [...this.#peers.values()].some((peer) => peer.live);
    if (this.status !== "connected" || !live) return void this.#reconnect();
    this.#closeNode(new Error("The node is gone."));
    void this.#return();
    this.#steer();
  }

  #closeNode(reason: Error) {
    this.#joined?.reject(reason);
    this.#answered?.reject(reason);
    this.#answered = null;
    this.#pub?.close();
    this.#sub?.close();
    this.#pub = this.#sub = null;
    this.#transforms.clear();
    this.#onNode = false;
    this.#offering = queue();
    this.#answering = queue();
    for (const slot of this.#slots) slot.node = null;
    for (const share of [...this.#incoming.keys()]) this.#drop(share);
  }

  /** Joins on the node as well, once it's back. Our shares stay what they are. */
  async #return() {
    const generation = this.#generation;
    if (this.#returning === generation) return;
    this.#returning = generation;
    const stale = () => generation !== this.#generation;
    let wait = 1000;
    while (!this.#onNode) {
      await sleep(wait);
      if (stale()) return;
      wait = 1000;
      if (!this.#current?.nodeUp) continue;
      if (!this.#current.cameras) await this.#stopCamera(OLD_NODE);
      if (stale()) return;
      try {
        await this.#enter(() => App.CallReturn());
        if (stale()) return;
        this.#open();
        const pub = this.#pub!;
        for (const slot of this.#slots) if (slot.busy) await this.#carry(slot);
        await reached(pub);
        if (stale()) return;
        if (pub === this.#pub) this.#reached();
      } catch (error) {
        if (stale()) return;
        console.warn("return to the node", error);
        this.#closeNode(new Error("The node is gone."));
        wait = 10_000;
      }
    }
    this.#returning = 0;
    this.#sendStatus();
    this.#sendWatching();
    this.#steer();
  }

  /** Tears down the transport but keeps the microphone, shared screens and camera open. */
  #disconnect() {
    for (const timer of this.#timers) clearInterval(timer);
    this.#timers = [];
    for (const peer of this.#peers.values()) peer.close();
    this.#peers.clear();
    this.#closeNode(new Error("The call ended."));
    this.#mediaKey = null; // the next call can have another one, see #learnKey
    this.#requesting = queue();
    this.#filming = queue();
    this.#slots = [];
    this.#toNode = true;
    this.#allDirect = this.direct = false;
    this.#since = -Infinity;
    for (const name of this.#keyed)
      this.#worker?.postMessage({ name, key: null } satisfies KeyMessage);
    this.#keyed.clear();
    this.#traffic = this.#measured = null;
    for (const screen of this.#screens) screen.id = "";
    if (this.#camera) this.#camera.id = "";
    this.sharing = [];
    this.streams = {};
    this.#setWatched([]);
    this.speaking = {};
    this.stats = NO_STATS;
  }

  /** Starts over with the same microphone, screens and camera once we can reach anyone. */
  async #reconnect() {
    if (this.status === "idle") return;
    for (const { key, shares } of this.#participants()) {
      if (shares.some((s) => s.kind === "screen" && this.#watched.includes(s.id)))
        this.#rewatch.add(key);
    }
    const generation = ++this.#generation;
    this.status = "reconnecting";
    this.#disconnect();
    while (generation === this.#generation) {
      if (this.#current?.online) {
        try {
          await this.#connect(generation);
          if (generation !== this.#generation) return;
          // The others reconnect in their own time, so keep looking for a while.
          setTimeout(() => generation === this.#generation && this.#rewatch.clear(), REWATCH_FOR);
          return;
        } catch {
          if (generation !== this.#generation) return;
          this.#disconnect();
        }
      }
      await sleep(1000);
    }
  }

  /** The same as comparing the status, for code where TypeScript assumes it can't have changed. */
  get #idle() {
    return this.status === "idle";
  }

  // --- Messages from the node and from others in the call ---

  #event(event: CallEvent) {
    switch (event.type) {
      case "joined":
        this.#joined?.resolve(!event.direct);
        break;
      case "failed":
        if (this.#joined) this.#joined.reject(new Error(event.reason));
        else if (this.status !== "idle") void this.#fail(explain(event.reason));
        break;
      case "lost":
        this.#nodeGone();
        break;
      case "moved":
        void this.#reconnect();
        break;
      case "ended":
        if (this.status !== "idle") void this.#fail(event.reason);
        break;
      case "tell":
        this.#peers.get(event.key)?.hear(event.data);
        break;
      case "answer":
        this.#answered?.resolve(event.sdp);
        break;
      case "offer": {
        const sub = this.#sub;
        void this.#answering(async () => {
          if (!sub || sub !== this.#sub) return;
          await sub.setRemoteDescription({ type: "offer", sdp: event.sdp });
          // In stereo, whatever it is. A microphone just sounds the same on both sides.
          const { sdp } = await sub.createAnswer();
          const tuned = askAgain(tuneSound(sdp!, () => "screen"));
          await sub.setLocalDescription({ type: "answer", sdp: tuned });
          await App.CallAnswer(sub.localDescription!.sdp);
        }).catch((error) => {
          if (sub !== this.#sub) return; // we hung up meanwhile
          console.error("answer streams", error);
          this.#nodeGone();
        });
      }
    }
  }

  #update(state: State) {
    this.#state = state;
    if (this.status === "idle") return;
    const server = this.#current;
    if (!server || !server.channels.some((c) => c.id === this.channel)) {
      void this.#fail("The voice channel was removed.");
      return;
    }
    const others = this.#others();
    const live = new Set(others.flatMap((p) => p.shares.map((s) => s.id)));
    if (this.#watched.some((id) => !live.has(id))) {
      this.#setWatched(this.#watched.filter((id) => live.has(id)));
      this.#sendWatching(); // or it would start again along with the next share
    }
    for (const id of this.#incoming.keys()) if (!live.has(id)) this.#drop(id);
    for (const id of Object.keys(this.streams)) if (!live.has(id)) this.#show(id); // hides it
    for (const { key, shares } of others) {
      for (const share of shares) {
        void this.#learnKey(share.id, key);
        if (share.kind === "screen" && this.status === "connected" && this.#rewatch.has(key))
          this.watch(share.id);
      }
      this.#adjust(key);
    }
    this.#meet();
    this.#steer();
  }

  get #me() {
    return this.#state.me?.key ?? "";
  }

  get #current() {
    return this.#state.servers.find((s) => s.id === this.server);
  }

  #participants(): Participant[] {
    return this.#current?.calls.find((c) => c.channel === this.channel)?.participants ?? [];
  }

  /** Without us. With our key there can still be an earlier connection that the node hasn't missed yet. */
  #others(): Participant[] {
    const own = new Set(this.#slots.map((s) => s.id));
    return this.#participants().filter(
      (p) => p.key !== this.#me || p.shares.some((s) => !own.has(s.id)),
    );
  }

  // --- Direct connections ---

  #host: Host = {
    slots: () => this.#slots,
    watching: () => this.#watched,
    onNode: () => this.#onNode,
    willing: () => !this.#leaving,
    learnKey: (share, sender) => this.#learnKey(share, sender),
    transform: (...args) => this.#transform(...args),
    play: (receiver) => {
      const player = new Player(receiver, this.#context!, this.audio.output);
      player.silent = true; // until #adjust
      return player;
    },
    changed: () => this.#steer(),
  };

  /** Connects to everyone in a small call who allows it, and drops who left. */
  #meet() {
    if (this.status !== "connected") return;
    const others = this.#others();
    const open = new Set(this.#current?.members.filter((m) => m.direct).map((m) => m.key));
    for (const [key, peer] of this.#peers) {
      if (open.has(key) && others.some((p) => p.key === key)) continue;
      peer.close();
      this.#peers.delete(key);
    }
    if (others.length > MOST_DIRECT && this.#onNode) return;
    for (const { key } of others) {
      if (key !== this.#me && open.has(key) && !this.#peers.has(key))
        this.#peers.set(key, new Peer(key, this.#me < key, this.#host));
    }
  }

  /**
   * Decides which way sound and video go. What we send goes to everyone directly,
   * or if that isn't possible for someone, to everyone through the node: sending
   * the same thing both ways would cost more than either.
   *
   * To switch without a gap, both ways run for a moment, and the others change
   * over halfway. To go direct, that moment starts once everyone gets our sound.
   */
  #steer() {
    if (this.status !== "connected") return;
    const others = this.#others();
    const possible =
      !this.#leaving &&
      others.length > 0 &&
      others.length <= MOST_DIRECT &&
      others.every((p) => this.#peers.get(p.key)?.hears);
    const all = possible && others.every((p) => this.#peers.get(p.key)!.gets);
    if (all !== this.#allDirect) {
      this.#allDirect = all;
      this.#since = performance.now();
    }
    const age = performance.now() - this.#since;
    const switched = age > SWITCH;
    const done = age > 2 * SWITCH;
    this.#toNode = !all || !done;
    const views = others.map((p) => p.view);
    for (const slot of this.#slots) {
      if (slot.kind === "camera" && slot.busy)
        slot.quality = cameraQuality(slot.id, views, others.length + 1);
      if (slot.node) feed(slot.node, this.#toNode && slot.busy ? slot : null).catch(() => {});
    }
    for (const [key, peer] of this.#peers) {
      const only = !this.#onNode || peer.news?.node === false;
      peer.steer(
        only || possible || !done,
        only || (all ? switched : !switched && peer.gets), // at once if it has gone silent
      );
      if (others.length > MOST_DIRECT && done && !only) {
        peer.close();
        this.#peers.delete(key);
      }
    }
    this.direct = !this.#onNode || (all && others.every((p) => this.#via(p.key)));
    for (const key of new Set(others.map((p) => p.key))) this.#adjust(key);
    for (const share of this.#watched) this.#show(share);
  }

  /** The direct connection on which to listen to someone, or null for the node. */
  #via(key: string): Peer | null {
    const peer = this.#peers.get(key);
    return peer?.live && (peer.news!.listen || !this.#onNode) ? peer : null;
  }

  /** What we receive of a share, the way we are to play it. */
  #entries(share: string, owner: string): Incoming[] {
    const peer = this.#via(owner);
    return (peer ? peer.incoming.get(share) : this.#incoming.get(share)) ?? [];
  }

  async leaveDirect(turnOff: () => Promise<void>) {
    this.#leaving = true;
    this.#steer();
    if (this.#onNode && this.#peers.size) await sleep(3 * SWITCH);
    try {
      await turnOff();
    } finally {
      this.#leaving = false;
    }
  }

  #tick() {
    if (!this.#onNode && !this.#current?.online) return void this.#reconnect();
    for (const peer of this.#peers.values()) peer.tick();
    this.#steer();
  }

  // --- Encryption ---

  /**
   * Every stream has its own key, derived from the server's secret, the share
   * id and the sender. If the node passes a stream off as someone else's, the
   * key comes out wrong and nothing plays. Each is only made once, so not before
   * we have the secret of this call.
   */
  async #learnKey(share: string, sender: string) {
    const mediaKey = this.#mediaKey;
    if (!mediaKey || !this.#worker) return;
    for (const kind of ["audio", "video"]) {
      const name = keyName(share, kind);
      if (this.#keyed.has(name)) continue;
      this.#keyed.add(name);
      const text = new TextEncoder();
      const key = await crypto.subtle.deriveBits(
        {
          name: "HKDF",
          hash: "SHA-256",
          salt: text.encode(share),
          info: text.encode(`sept-frame-v1 ${sender} ${kind}`),
        },
        mediaKey,
        256,
      );
      if (mediaKey !== this.#mediaKey) return; // we left meanwhile
      if (this.#keyed.has(name)) this.#worker.postMessage({ name, key } satisfies KeyMessage);
    }
  }

  #transform(
    target: RTCRtpSender | RTCRtpReceiver,
    op: TransformOptions["op"],
    share: string,
    kind: string,
  ) {
    // The node uses a finished share's line again for the next. The transform has to stay:
    // after another took its place, WebKit sometimes plays the sound without decrypting it.
    const key = keyName(share, kind);
    const known = this.#transforms.get(target);
    if (known) return known.postMessage(key);
    const { port1, port2: next } = new MessageChannel();
    this.#transforms.set(target, port1);
    const options: TransformOptions = { op, key, next };
    (target as Transformable).transform = new RTCRtpScriptTransform(this.#worker!, options, [next]);
  }

  // --- Sending ---

  async #publish(
    kind: Slot["kind"],
    video: MediaStreamTrack | null,
    audio: MediaStreamTrack | null,
    quality: Quality | null = null,
  ) {
    // Reusing a finished share's slot avoids renegotiating, and keeps the
    // connections from growing with every share.
    let slot = this.#slots.find((s) => s.kind === kind && !s.busy);
    if (!slot) this.#slots.push((slot = newSlot(kind)));
    // Taken before we wait for anything, or another share could take it as well.
    Object.assign(slot, { busy: true, video, audio, quality });
    const pub = this.#pub;
    const generation = this.#generation;
    try {
      await this.#learnKey(slot.id, this.#me);
      if (pub) await this.#carry(slot);
      else await App.CallPublish(slot.id, kind);
    } catch (error) {
      if (generation !== this.#generation) throw error; // or it would show up in the next call
      if (pub === this.#pub) {
        await this.#release(slot); // the others may have heard of it already
        // It may be only half set up on the node, so the next one starts over.
        slot.node?.video?.stop();
        slot.node?.audio.stop();
        slot.node = null;
        throw error;
      }
      // The node went away meanwhile, but the call didn't.
      await App.CallPublish(slot.id, kind);
    }
    this.#steer();
    return slot;
  }

  /** Publishes what is in a slot on the node. */
  async #carry(slot: Slot) {
    const pub = this.#pub;
    if (!pub) throw new Error("The call ended.");
    if (slot.node) {
      await feed(slot.node, this.#toNode ? slot : null);
      await App.CallPublish(slot.id, slot.kind);
      return;
    }
    const init: RTCRtpTransceiverInit = { direction: "sendonly", streams: [slot.stream] };
    const video = slot.kind === "mic" ? null : pub.addTransceiver("video", init);
    const audio = pub.addTransceiver("audio", init);
    slot.node = { video, audio };
    this.#transform(audio.sender, "encrypt", slot.id, "audio");
    if (video) {
      this.#transform(video.sender, "encrypt", slot.id, "video");
      preferCodecs(video);
    }
    await feed(slot.node, this.#toNode ? slot : null);
    await App.CallPublish(slot.id, slot.kind);
    await this.#offer(pub);
    if (video && slot.quality) await limit(video.sender, slot.quality);
  }

  #offer(pub: RTCPeerConnection) {
    return this.#offering(async () => {
      await pub.setLocalDescription(await pub.createOffer());
      const answer = new Promise<string>((resolve, reject) => {
        const timer = setTimeout(
          () => this.#answered?.reject(new Error("The node didn't answer. Try again.")),
          REPLY_TIMEOUT,
        );
        this.#answered = {
          resolve: (sdp) => (clearTimeout(timer), resolve(sdp)),
          reject: (reason) => (clearTimeout(timer), reject(reason)),
        };
      });
      answer.catch(() => {}); // it can fail before we get to wait for it
      await App.CallOffer(pub.localDescription!.sdp);
      const kindOf = (mid?: string) =>
        this.#slots.some((s) => s.kind === "screen" && s.node?.audio.mid === mid)
          ? "screen"
          : "voice";
      const sdp = tuneSound(await answer, kindOf);
      const loud = this.#slots.some((s) => s.kind === "screen" && s.audio);
      await pub.setRemoteDescription({ type: "answer", sdp: loud ? startFast(sdp) : sdp });
    });
  }

  async share(quality: ShareQuality) {
    if (this.status !== "connected") return;
    const { fps, hint } = QUALITY[quality];
    const { server, channel } = this;
    let stream: MediaStream;
    const asked = performance.now();
    try {
      stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: { max: fps } },
        // Without what we play ourselves, or the others would hear their own voices.
        audio: { restrictOwnAudio: true } as MediaTrackConstraints,
      });
    } catch (error) {
      if ((error as DOMException).name !== "NotAllowedError") {
        this.error = `Couldn't share the screen: ${explain(error)}`;
      } else if (performance.now() - asked < 300) {
        // Cancelling the picker gives the same error, but nobody is that fast:
        // the system refused before showing it.
        this.error =
          "Sept isn't allowed to record the screen. You can allow it in your system's privacy settings.";
      }
      return;
    }
    if (this.#idle || this.server !== server || this.channel !== channel) {
      for (const track of stream.getTracks()) track.stop(); // the call ended meanwhile
      return;
    }
    for (const track of stream.getVideoTracks()) track.contentHint = hint;
    const screen: Screen = { stream, quality, id: "" };
    this.#screens.add(screen);
    for (const video of stream.getVideoTracks())
      video.onended = () => void this.#stopScreen(screen);
    if (this.status !== "connected") return; // connecting publishes it
    const generation = this.#generation;
    try {
      await this.#publishScreen(screen);
    } catch (error) {
      if (generation !== this.#generation) return;
      await this.#stopScreen(screen);
      this.error = `Couldn't share the screen: ${explain(error)}`;
    }
  }

  async #publishScreen(screen: Screen) {
    const generation = this.#generation;
    const { stream, quality } = screen;
    const [video] = stream.getVideoTracks();
    if (!video || video.readyState === "ended") return this.#stopScreen(screen);
    const slot = await this.#publish("screen", video, stream.getAudioTracks()[0] ?? null, quality);
    if (generation !== this.#generation) return;
    if (!this.#screens.has(screen)) return this.#release(slot); // stopped meanwhile
    screen.id = slot.id;
    this.streams = { ...this.streams, [slot.id]: new MediaStream([video]) };
    this.sharing = [...this.sharing, slot.id];
  }

  async stopShare(id: string) {
    const screen = [...this.#screens].find((s) => s.id === id);
    if (screen) await this.#stopScreen(screen);
  }

  async #stopScreen(screen: Screen) {
    this.#screens.delete(screen);
    for (const track of screen.stream.getTracks()) track.stop();
    const slot = this.#slots.find((s) => s.id === screen.id);
    if (!slot) return;
    this.sharing = this.sharing.filter((share) => share !== slot.id);
    const { [slot.id]: _, ...rest } = this.streams;
    this.streams = rest;
    await this.#release(slot);
  }

  get camera() {
    return this.#camera !== null;
  }

  async setCamera(on: boolean) {
    if (!on) return this.#stopCamera();
    if (this.#camera || this.#idle) return;
    if (this.status === "connected" && !this.#current?.cameras) {
      this.error = OLD_NODE;
      return;
    }
    const camera: Camera = { track: null, id: "" };
    this.#camera = camera;
    let track: MediaStreamTrack;
    try {
      track = await openCamera(this.audio.camera);
    } catch (error) {
      if (this.#camera === camera) await this.#stopCamera(explainCamera(error));
      return;
    }
    if (this.#camera !== camera) return track.stop(); // turned off again, or we hung up
    camera.track = track;
    track.contentHint = QUALITY.large.hint;
    // Another camera may show something else, so we don't switch to one by ourselves.
    track.onended = () => {
      if (this.#camera === camera)
        void this.#stopCamera("The camera stopped. It was unplugged, or another app took it.");
    };
    if (this.status === "connected") await this.#publishCamera(camera); // or connecting does it
  }

  async #publishCamera(camera: Camera) {
    const generation = this.#generation;
    const stale = () => generation !== this.#generation;
    if (!this.#current?.cameras) return this.#stopCamera(OLD_NODE);
    try {
      await this.#filming(async () => {
        if (stale() || this.#camera !== camera) return;
        const slot = await this.#publish("camera", camera.track, null, "large");
        if (stale()) return;
        if (this.#camera !== camera) return this.#release(slot); // turned off meanwhile
        camera.id = slot.id;
        this.streams = { ...this.streams, [slot.id]: new MediaStream([camera.track!]) };
      });
    } catch (error) {
      if (!stale() && this.#camera === camera) await this.#stopCamera(explainCamera(error));
    }
  }

  async #stopCamera(problem = "") {
    const camera = this.#camera;
    if (!camera) return;
    camera.track?.stop(); // before anything that takes time, so that its light goes off
    this.#camera = null;
    if (problem) this.error = problem;
    const { [camera.id]: _, ...rest } = this.streams;
    this.streams = rest;
    await this.#filming(async () => {
      const slot = this.#slots.find((s) => s.id === camera.id);
      if (slot) await this.#release(slot);
    });
  }

  /** Ends a share and makes its slot available for the next. */
  async #release(slot: Slot) {
    await App.CallUnpublish(slot.id).catch(() => {});
    if (slot.node) await feed(slot.node, null).catch(() => {});
    Object.assign(slot, { busy: false, video: null, audio: null, quality: null });
    this.#steer();
  }

  // --- Receiving ---

  #receive({ track, receiver, streams: [stream] }: RTCTrackEvent) {
    if (!stream) return;
    const share = stream.id;
    this.#transform(receiver, "decrypt", share, track.kind);
    const entry: Incoming = {
      track,
      player:
        track.kind === "audio" ? new Player(receiver, this.#context!, this.audio.output) : null,
    };
    this.#incoming.set(share, [...(this.#incoming.get(share) ?? []), entry]);
    this.#show(share);
    // Only this track: someone who came back uses the same id for the next ones.
    stream.onremovetrack = (event) => {
      const entries = this.#incoming.get(share) ?? [];
      const rest = entries.filter((e) => e.track !== event.track);
      if (rest.length === entries.length) return;
      for (const { track, player } of entries) if (track === event.track) player?.close();
      if (rest.length) this.#incoming.set(share, rest);
      else this.#incoming.delete(share);
      this.#show(share);
    };
    const owner = this.#participants().find((p) => p.shares.some((s) => s.id === share));
    if (owner) {
      void this.#learnKey(share, owner.key);
      this.#adjust(owner.key);
    } else if (entry.player) {
      entry.player.silent = this.deafened;
    }
  }

  #drop(share: string) {
    for (const { player } of this.#incoming.get(share) ?? []) player?.close();
    this.#incoming.delete(share);
    this.#show(share);
  }

  #setWatched(ids: string[]) {
    this.#watched = this.watching = ids;
  }

  watch(id: string) {
    if (this.status !== "connected" || this.#watched.includes(id)) return;
    this.#setWatched([...this.#watched, id]);
    this.#show(id);
    this.#sendWatching();
    this.#steer();
  }

  unwatch(id: string) {
    if (!this.#watched.includes(id)) return;
    this.#setWatched(this.#watched.filter((other) => other !== id));
    const owner = this.#participants().find((p) => p.shares.some((s) => s.id === id));
    if (owner) this.#rewatch.delete(owner.key);
    this.#show(id);
    this.#sendWatching();
    this.#steer();
  }

  /**
   * Shows or hides a share's picture. Its tracks stay until the node removes
   * them: if we watch it again before that, we aren't sent new ones.
   */
  #show(share: string) {
    if (this.#slots.some((s) => s.id === share)) return; // our own
    const { [share]: shown, ...rest } = this.streams;
    const owner = this.#participants().find((p) => p.shares.some((s) => s.id === share));
    const entries = owner ? this.#entries(share, owner.key) : [];
    const video = entries.findLast((e) => e.track.kind === "video")?.track;
    if (!video || !this.#watched.includes(share)) {
      if (shown) this.streams = rest;
    } else if (shown?.getVideoTracks()[0] !== video) {
      this.streams = { ...rest, [share]: new MediaStream([video]) };
    }
    if (owner) this.#adjust(owner.key);
  }

  setView(view: string) {
    if (view === this.#view) return;
    this.#view = view;
    this.#sendStatus();
  }

  // Requests to Go can overtake each other, so these go one at a time, each with
  // the newest list.
  #sendWatching() {
    void this.#requesting(async () => this.#pub && App.CallWatch(this.#watched)).catch((error) =>
      console.warn("watch", error),
    );
  }

  // --- Sound ---

  setMuted(muted: boolean) {
    if (!muted && this.deafened) return this.setDeafened(false);
    this.muted = muted;
    if (this.#mic) this.#mic.enabled = !muted;
    this.#sendStatus();
  }

  setDeafened(deafened: boolean) {
    if (deafened === this.deafened) return;
    if (deafened) this.#mutedBeforeDeafen = this.muted;
    this.deafened = deafened;
    this.muted = deafened || this.#mutedBeforeDeafen;
    if (this.#mic) this.#mic.enabled = !this.muted;
    for (const { key } of this.#participants()) this.#adjust(key);
    this.#sendStatus();
  }

  #sendStatus() {
    void this.#requesting(async () => {
      if (this.status === "connected") await App.CallStatus(this.muted, this.deafened, this.#view);
    }).catch(() => {});
  }

  volume(key: string, of: Share["kind"]) {
    return this.#volumes[volumeId(key, of)] ?? 1;
  }

  setVolume(key: string, of: Share["kind"], volume: number) {
    this.#volumes[volumeId(key, of)] = Math.min(Math.max(volume, 0), 2);
    save("sept.volumes", this.#volumes);
    this.#adjust(key);
  }

  #adjust(key: string) {
    for (const participant of this.#participants()) {
      if (participant.key !== key) continue;
      for (const { id, kind } of participant.shares) {
        // Cameras have no sound. If one does, whoever sends it is up to something.
        const hidden = kind === "camera" || (kind === "screen" && !this.#watched.includes(id));
        const playing = this.#entries(id, key);
        const direct = this.#peers.get(key)?.incoming.get(id) ?? [];
        for (const entry of [...(this.#incoming.get(id) ?? []), ...direct]) {
          if (!entry.player) continue;
          entry.player.volume = this.volume(key, kind);
          entry.player.silent = this.deafened || hidden || !playing.includes(entry);
        }
      }
    }
  }

  async setAudio(settings: Partial<AudioSettings>) {
    const before = this.audio;
    this.audio = { ...before, ...settings };
    save("sept.audio", this.audio);
    if (this.audio.output !== before.output) {
      for (const { incoming } of [{ incoming: this.#incoming }, ...this.#peers.values()]) {
        for (const { player } of [...incoming.values()].flat())
          void player?.setOutput(this.audio.output);
      }
    }
    if (this.camera && this.audio.camera !== before.camera) {
      await this.setCamera(false);
      await this.setCamera(true);
    }
    const { output: _, camera: __, ...capture } = settings;
    if (Object.keys(capture).length > 0 && this.status !== "idle") await this.#replaceMic();
  }

  async devices() {
    const all = (await navigator.mediaDevices?.enumerateDevices()) ?? [];
    // Names and ids stay hidden until the microphone or camera has been allowed once.
    const usable = all.filter((d) => d.deviceId !== "");
    return {
      inputs: usable.filter((d) => d.kind === "audioinput"),
      outputs:
        "setSinkId" in HTMLMediaElement.prototype
          ? usable.filter((d) => d.kind === "audiooutput")
          : [],
      cameras: usable.filter((d) => d.kind === "videoinput"),
    };
  }

  async #openMic() {
    const { input, noiseSuppression, echoCancellation, autoGain } = this.audio;
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          deviceId: input ? { ideal: input } : undefined,
          noiseSuppression,
          echoCancellation,
          autoGainControl: autoGain,
        },
      });
      if (this.status === "idle") {
        for (const track of stream.getTracks()) track.stop();
        return;
      }
      this.#mic?.stop();
      this.#mic = stream.getAudioTracks()[0] ?? null;
      if (this.#mic) this.#mic.enabled = !this.muted;
    } catch (error) {
      if (this.#mic?.readyState === "live") return; // they still hear us
      const denied = (error as DOMException).name === "NotAllowedError";
      this.error = denied
        ? "Sept isn't allowed to use the microphone, so others can't hear you. You can allow it in your system's privacy settings."
        : "No working microphone was found, so others can't hear you.";
    }
  }

  /**
   * Moves to another microphone when ours is gone, or when the one we should use has come: the
   * chosen one, or else the system's, which is the first. Starting one can change the devices
   * again, so if we still don't have it then, we leave it at that.
   */
  async #followMic() {
    const off = () => !this.#mic && this.status !== "connected"; // or about to open
    if (off()) return;
    const { inputs } = await this.devices();
    if (off()) return; // they hung up meanwhile
    const right = inputs.find((d) => d.deviceId === this.audio.input) ?? inputs[0];
    // Chromium calls the system's one "default", whichever that is. Only its group tells.
    const name = (d?: { deviceId?: string; groupId?: string }) =>
      d?.deviceId === "default" ? `default ${d.groupId}` : `${d?.deviceId}`;
    const before = this.#wanted;
    this.#wanted = name(right);
    const better = right && ![before, name(this.#mic?.getSettings())].includes(this.#wanted);
    if (better || this.#mic?.readyState === "ended") await this.#replaceMic();
  }

  async #replaceMic() {
    await this.#openMic();
    const [slot] = this.#slots;
    if (slot?.busy) slot.audio = this.#mic;
    this.#steer();
  }

  // --- Measuring ---

  /** All connections, to the node and to others. */
  get #connections(): RTCPeerConnection[] {
    const all = [this.#pub, this.#sub, ...[...this.#peers.values()].map((peer) => peer.pc)];
    return all.filter((pc) => pc !== null);
  }

  async #measureLevels() {
    const generation = this.#generation;
    const connections = this.#connections;
    const reports = await Promise.all(connections.map((pc) => pc.getStats()));
    if (generation !== this.#generation) return;
    const levels = new Map<string, number>();
    let own = 0;
    connections.forEach((pc, i) => {
      // By line, because WebKit gives every track the name of the first.
      const tracks = new Map(pc.getTransceivers().map((t) => [t.mid, t.receiver.track.id]));
      for (const report of reports[i].values()) {
        if (report.kind !== "audio") continue;
        if (report.type === "inbound-rtp")
          levels.set(tracks.get(report.mid) ?? report.trackIdentifier, report.audioLevel ?? 0);
        else if (report.type === "media-source" && report.trackIdentifier === this.#mic?.id)
          own = Math.max(own, report.audioLevel ?? 0);
      }
    });
    const speaking: Record<string, boolean> = {};
    for (const { session, key, muted, shares } of this.#participants()) {
      const mic = shares.find((s) => s.kind === "mic");
      if (!mic) continue;
      const level = this.#slots.some((s) => s.id === mic.id)
        ? own
        : Math.max(
            0,
            ...this.#entries(mic.id, key).map(
              ({ track, player }) => player?.level ?? levels.get(track.id) ?? 0,
            ),
          );
      speaking[session] = !muted && level > 0.015;
    }
    if (JSON.stringify(speaking) !== JSON.stringify(this.speaking)) this.speaking = speaking;
  }

  #traffic: Traffic | null = null;

  /** The last measurement, and the screen that got stuck in it, see #stuck. */
  #measured: (Pick<CallStats, "rtt" | "loss" | "held"> & { stuck: string }) | null = null;

  async #measureTraffic() {
    const generation = this.#generation;
    const now: Traffic = { at: performance.now(), totals: new Map() };
    let rtt = 0;
    let lostUp = 0;
    let held: CallStats["held"] = "";
    const moving = new Set<MediaStreamTrack>();
    for (const pc of this.#connections) {
      const total = { up: 0, down: 0, received: 0, lost: 0 };
      const used = !this.direct || (pc !== this.#pub && pc !== this.#sub);
      if (used && pc.connectionState === "disconnected") lostUp = 1; // nothing gets through
      const film = this.#camera?.track;
      const lines = pc.getTransceivers();
      const filmed = film && lines.find((t) => t.sender.track === film)?.mid;
      for (const report of (await pc.getStats()).values()) {
        if (report.type === "candidate-pair" && report.nominated && report.currentRoundTripTime) {
          if (used) rtt = Math.max(rtt, report.currentRoundTripTime * 1000);
        } else if (report.type === "outbound-rtp") {
          total.up += report.bytesSent;
          if (!used || !this.sharing.length || (filmed && report.mid === filmed)) continue;
          if (report.qualityLimitationReason === "bandwidth") held = "upload";
          else if (report.qualityLimitationReason === "cpu") held ||= "computer";
        } else if (report.type === "remote-inbound-rtp") {
          if (used) lostUp = Math.max(lostUp, report.fractionLost ?? 0);
        } else if (report.type === "inbound-rtp") {
          total.down += report.bytesReceived;
          total.received += report.packetsReceived;
          total.lost += report.packetsLost;
          const line = lines.find((t) => t.mid === report.mid);
          if (line && report.framesPerSecond >= PICTURES) moving.add(line.receiver.track);
        }
      }
      now.totals.set(pc, total);
    }
    if (generation !== this.#generation) return;
    const before = this.#traffic;
    this.#traffic = now;
    if (!before) return;
    const since = { up: 0, down: 0, received: 0, lost: 0 };
    for (const [pc, total] of now.totals) {
      const last = before.totals.get(pc);
      if (!last) continue;
      for (const key of ["up", "down", "received", "lost"] as const)
        since[key] += Math.max(0, total[key] - last[key]);
    }
    const rate = (bytes: number) => Math.round((bytes * 8) / (now.at - before.at));
    const total = since.lost + since.received;
    const missing = total ? (100 * since.lost) / total : 0;
    const loss = Math.max(100 * lostUp, missing);
    // Short trouble is normal, for instance when a screen share starts, so only
    // what lasts for two measurements counts.
    const last = this.#measured;
    const stuck = missing > MISSING ? this.#stuck(moving) : "";
    this.#measured = { rtt, loss, held, stuck };
    if (stuck && stuck === last?.stuck) {
      this.unwatch(stuck);
      this.error = "Your connection is too slow for this screen. You can try again later.";
    }
    this.stats = {
      rtt: Math.min(rtt, last?.rtt ?? rtt),
      up: rate(since.up),
      down: rate(since.down),
      loss: Math.min(loss, last?.loss ?? 0),
      held: held === last?.held ? held : "",
    };
  }

  /**
   * The last screen we began to watch that shows no moving picture. If that's because it
   * doesn't fit through our line, it takes the voices with it.
   */
  #stuck(moving: Set<MediaStreamTrack>): string {
    const isStuck = (id: string) => {
      const owner = this.#others().find((p) =>
        p.shares.some((s) => s.id === id && s.kind === "screen"),
      );
      return owner && !this.#entries(id, owner.key).some(({ track }) => moving.has(track));
    };
    return this.#watched.findLast(isStuck) ?? "";
  }

  dismissError() {
    this.error = "";
  }
}

export const call: CallEngine = new Call();
