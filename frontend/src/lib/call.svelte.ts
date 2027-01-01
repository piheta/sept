import { Events as Wails } from "@wailsio/runtime";
import * as App from "../../bindings/github.com/piheta/sept/internal/app/app";
import type { CallEvent } from "../../bindings/github.com/piheta/sept/internal/app/models";
import { backend, base64 } from "./backend";
import type { KeyMessage, TransformOptions } from "./e2ee.worker";
import E2EEWorker from "./e2ee.worker?worker";
import {
  askAgain,
  cameraSizes,
  feed,
  limit,
  newSlot,
  preferCodecs,
  QUALITY,
  queue,
  REWATCH_FOR,
  startFast,
  tuneSound,
  type Incoming,
  type Quality,
  type Slot,
} from "./media";
import { STILL, still } from "./picture";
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
/** How long after a screen began it can get its full size at once, in ms, see #enlarge, */
const OPENING = 5000;
/** and how fast our line has to be for that, in bit/s. */
const FAST = 2_500_000;
/** How long sound may take to get through to the node. */
const REACH_TIMEOUT = 12_000;

/** How long cameras stay small after our line was too slow, in ms. */
const PATIENCE = 60_000;
/** The same if others have the same line, as they would suffer from each try. */
const SHARED = 10 * 60_000;
/** How long it takes until cameras that got smaller again don't hold up anything any more, in ms. */
const SETTLES = 5000;

const NO_STATS: CallStats = { rtt: 0, up: 0, down: 0, loss: 0, held: "" };
/** Bytes in both directions, and the packets that we got or missed. */
const NO_TRAFFIC = { up: 0, down: 0, received: 0, lost: 0 };

/** A screen we share. */
interface Screen {
  stream: MediaStream;
  quality: ShareQuality;
  /** The share's id, or empty while it isn't published. */
  id: string;
  /** What people see of it who don't watch it, and when that was made. */
  still?: { jpeg: string; at: number };
  /** Until when it can be enlarged. */
  opening?: number;
}

/** Our camera, from the click that turns it on until it's off. */
interface Camera {
  /** Null until it opens. */
  track: MediaStreamTrack | null;
  /** The share's id, or empty while it isn't published. */
  id: string;
}

/** Totals of every connection at some moment. */
interface Traffic {
  at: number;
  totals: Map<RTCPeerConnection, typeof NO_TRAFFIC>;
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
  glancing = $state("");
  hidden = $state<string[]>([]);
  sharing = $state<string[]>([]);
  stats = $state<CallStats>(NO_STATS);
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

  #state: State = { me: null, servers: [], nodes: [], official: [], onlyOwn: false };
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
  /** What we tell the others about their cameras, see setView and #giveUp. */
  #view = "";
  #most: Participant["most"] = "";
  /** When cameras may get larger again, and how long they have to wait for that, see #tryLarger. */
  #largerAt = 0;
  #patience = PATIENCE;
  /** What we had and how our line was before cameras got larger, for a minute. */
  #before: { at: number; most: Participant["most"]; rtt: number; loss: number } | null = null;
  /** When we last went back to that. */
  #wentBack = -Infinity;
  /** The shares that we asked the node for. */
  #asked = "";
  /** The first is for the microphone. */
  #slots: Slot[] = [];

  /** Our connections to the node. */
  #pub: RTCPeerConnection | null = null;
  #sub: RTCPeerConnection | null = null;
  #incoming = new Map<string, Incoming[]>();
  #answered: { resolve: (sdp: string) => void; reject: (reason: Error) => void } | null = null;
  #joined: { resolve: () => void; reject: (reason: Error) => void } | null = null;

  #offering = queue();
  #answering = queue();
  #requesting = queue();
  /** Publishes our camera or takes it back, one after the other: there can only be one. */
  #filming = queue();
  /** For what opens another microphone, as the last one that opens stays. */
  #opening = queue();

  /** Increases whenever a call starts or ends, so late async work can tell it is stale. */
  #generation = 0;
  #timers: number[] = [];
  /** People whose screens we were watching when the connection dropped. */
  #rewatch = new Set<string>();

  constructor() {
    backend.on("state", (state) => this.#update(state));
    void backend.getState().then((state) => this.#update(state));
    Wails.On("call", ({ data }) => this.#event(data));
    navigator.mediaDevices?.addEventListener(
      "devicechange",
      () => void this.#opening(() => this.#followMic()),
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
    this.hidden = [];
    this.#anySize();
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
    await this.#enter(key);
    if (stale()) return;
    // At once, or we miss the first offer. They start working when something is published.
    this.#pub = new RTCPeerConnection();
    this.#sub = new RTCPeerConnection();
    this.#sub.ontrack = (event) => this.#receive(event);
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
    await reached(this.#pub);
    if (stale()) return;
    this.#guard();
    this.status = "connected";
    this.#sendStatus();
    this.#timers.push(
      window.setInterval(() => void this.#measureLevels(), 200),
      window.setInterval(() => void this.#measureTraffic(), 2000),
      window.setInterval(() => this.#feed(), 500),
      window.setInterval(() => this.#tryLarger(), 1000),
    );
    void this.#measureTraffic(); // the baseline for the first interval
    this.#update(this.#state); // or it takes until something changes to watch screens again
    const screens = [...this.#screens]; // those added from here on publish themselves
    if (this.#camera?.track) await this.#publishCamera(this.#camera);
    if (stale()) return;
    for (const screen of screens) {
      await this.#publishScreen(screen);
      if (stale()) return;
    }
  }

  /** Waits until the node has let us into the call. */
  #enter(join: Promise<unknown>) {
    return new Promise<void>((resolve, reject) => {
      const timer = setTimeout(
        () => this.#joined?.reject(new Error("The node didn't answer. Try again.")),
        REPLY_TIMEOUT,
      );
      const settle = () => {
        clearTimeout(timer);
        this.#joined = null;
      };
      this.#joined = {
        resolve: () => (settle(), resolve()),
        reject: (reason) => (settle(), reject(reason)),
      };
      join.catch((error) => this.#joined?.reject(error));
    });
  }

  /** Starts over when a connection to the node breaks. */
  #guard() {
    for (const pc of [this.#pub!, this.#sub!]) {
      let timer: ReturnType<typeof setTimeout>;
      const check = () => {
        clearTimeout(timer);
        if (pc.connectionState === "failed") void this.#reconnect();
        // Over TCP, a connection that goes nowhere never fails by itself.
        if (pc.connectionState === "connecting") timer = setTimeout(late, REACH_TIMEOUT);
      };
      const late = () => pc.connectionState === "connecting" && this.#reconnect();
      pc.onconnectionstatechange = check;
      check();
    }
  }

  /** Tears down the transport but keeps the microphone, shared screens and camera open. */
  #disconnect() {
    for (const timer of this.#timers) clearInterval(timer);
    this.#timers = [];
    const ended = new Error("The call ended.");
    this.#joined?.reject(ended);
    this.#answered?.reject(ended);
    this.#answered = null;
    this.#pub?.close();
    this.#sub?.close();
    this.#pub = this.#sub = null;
    this.#transforms.clear();
    for (const share of [...this.#incoming.keys()]) this.#drop(share);
    this.#mediaKey = null; // the next call can have another one, see #learnKey
    this.#offering = queue();
    this.#answering = queue();
    this.#requesting = queue();
    this.#filming = queue();
    this.#slots = [];
    for (const name of this.#keyed)
      this.#worker?.postMessage({ name, key: null } satisfies KeyMessage);
    this.#keyed.clear();
    this.#traffic = this.#measured = null;
    for (const screen of this.#screens) screen.id = "";
    if (this.#camera) this.#camera.id = "";
    this.sharing = [];
    this.streams = {};
    this.#setWatched([]);
    this.glancing = "";
    this.speaking = {};
    this.stats = NO_STATS;
  }

  /** Starts over with the same microphone, screens and camera once the node is there. */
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
        const { key, device } = this.#state.me!;
        if (this.#participants().some((p) => p.key === key && p.device !== device))
          return void this.#fail("You're in the call on another device now.");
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

  // --- Messages from the node ---

  #event(event: CallEvent) {
    switch (event.type) {
      case "joined":
        this.#joined?.resolve();
        break;
      case "failed":
        if (this.#joined) this.#joined.reject(new Error(event.reason));
        else if (this.status !== "idle") void this.#fail(explain(event.reason));
        break;
      case "lost":
        void this.#reconnect();
        break;
      case "ended":
        if (this.status !== "idle") void this.#fail(event.reason);
        break;
      case "slow":
        this.#giveUp(event.share, event.turn);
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
          void this.#reconnect();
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
    if (!live.has(this.glancing)) this.glancing = "";
    if (this.#asked !== this.#wantedShares.join()) this.#sendWatching(); // a small one came or went
    for (const id of this.#incoming.keys()) if (!live.has(id)) this.#drop(id);
    for (const id of Object.keys(this.streams)) if (!live.has(id)) this.#show(id); // hides it
    for (const { key, device, shares } of others) {
      for (const share of shares) {
        void this.#learnKey(share.id, device);
        if (share.kind === "screen" && this.status === "connected" && this.#rewatch.has(key))
          this.watch(share.id);
      }
      this.#adjust(key);
    }
    this.#feed();
  }

  /** This device. Two of someone's can be in a call for a moment. */
  get #me() {
    return this.#state.me?.device ?? "";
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
      (p) => p.device !== this.#me || p.shares.some((s) => !own.has(s.id)),
    );
  }

  // --- Encryption ---

  /**
   * Every stream has its own key, derived from the server's secret, the share
   * id and the device it's from. If the node passes a stream off as someone else's, the
   * key comes out wrong and nothing plays. Each is only made once, so not before
   * we have the secret of this call.
   */
  async #learnKey(share: string, device: string) {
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
          info: text.encode(`sept-frame-v1 ${device} ${kind}`),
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

  /** Sends what is in our slots, a camera only as sharp as the others need it. */
  #feed() {
    if (this.status !== "connected") return;
    const camera = this.#slots.find((s) => s.kind === "camera" && s.busy);
    const small = this.#slots.find((s) => s.kind === "small" && s.busy);
    const [first, second = null] = camera ? cameraSizes(camera.id, this.#others()) : [null];
    if (camera) camera.quality = first;
    if (small) small.quality = second;
    if (small && camera) small.video = camera.video; // it may be another one by now
    if (!small !== !second) void this.#filming(() => this.#publishSmall());
    for (const slot of this.#slots) if (slot.line) feed(slot.line, slot).catch(() => {});
  }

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
    const generation = this.#generation;
    try {
      await this.#learnKey(slot.id, this.#me);
      await this.#carry(slot);
    } catch (error) {
      if (generation !== this.#generation) throw error; // or it would show up in the next call
      await this.#release(slot); // the others may have heard of it already
      // It may be only half set up on the node, so the next one starts over.
      slot.line?.video?.stop();
      slot.line?.audio.stop();
      slot.line = null;
      throw error;
    }
    return slot;
  }

  /** Publishes what is in a slot. */
  async #carry(slot: Slot) {
    const pub = this.#pub;
    if (!pub) throw new Error("The call ended.");
    if (slot.line) {
      await feed(slot.line, slot);
      await App.CallPublish(slot.id, slot.kind);
      return;
    }
    const init: RTCRtpTransceiverInit = { direction: "sendonly", streams: [slot.stream] };
    const video = slot.kind === "mic" ? null : pub.addTransceiver("video", init);
    const audio = pub.addTransceiver("audio", init);
    slot.line = { video, audio };
    this.#transform(audio.sender, "encrypt", slot.id, "audio");
    if (video) {
      this.#transform(video.sender, "encrypt", slot.id, "video");
      preferCodecs(video);
    }
    await feed(slot.line, slot);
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
        this.#slots.some((s) => s.kind === "screen" && s.line?.audio.mid === mid)
          ? "screen"
          : "voice";
      const sdp = tuneSound(await answer, kindOf);
      // Only a screen, as a camera needs less and would take it from the voices. What comes after
      // these first pictures starts well by itself, because the browser knows the line by then.
      const first = pub.getTransceivers().find((t) => t.receiver.track.kind === "video");
      const fast = this.#slots.some((s) => s.kind === "screen" && s.line?.video === first);
      await pub.setRemoteDescription({ type: "answer", sdp: fast ? startFast(sdp) : sdp });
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
    void this.#keepStill(screen);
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
    if (quality === "motion") screen.opening = performance.now() + OPENING;
    this.streams = { ...this.streams, [slot.id]: new MediaStream([video]) };
    this.sharing = [...this.sharing, slot.id];
    this.#sendStill(screen);
  }

  /**
   * Makes a picture of a screen for people who don't watch it, and another when it's time. Only this
   * clock decides that: if those outside the call had a say in it, they could follow the screen.
   */
  async #keepStill(screen: Screen) {
    const [video] = screen.stream.getVideoTracks();
    while (this.#screens.has(screen)) {
      try {
        screen.still = { jpeg: await base64(await still(video)), at: Date.now() };
        this.#sendStill(screen);
      } catch (error) {
        if (this.#screens.has(screen)) console.warn("picture of a screen", error);
      }
      await sleep(STILL.every);
    }
  }

  /** Shows them the last one, also after a lost connection, when the node has none any more. */
  #sendStill(screen: Screen) {
    const { id, still } = screen;
    if (id && still && this.#screens.has(screen))
      App.CallStill(id, still.jpeg, still.at).catch(() => {});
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

  /** Begins or stops to send our camera a second time, for those whose line is too slow for it. */
  async #publishSmall() {
    const generation = this.#generation;
    const camera = this.#slots.find((s) => s.kind === "camera" && s.busy);
    const small = this.#slots.find((s) => s.kind === "small" && s.busy);
    const [, second] = camera ? cameraSizes(camera.id, this.#others()) : [];
    if (small && !second) await this.#release(small);
    if (small || !second) return;
    await this.#publish("small", camera!.video, null, second).catch((error) => {
      if (generation === this.#generation) console.warn("smaller camera", error);
    });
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
    if (slot.line) await feed(slot.line, null).catch(() => {});
    Object.assign(slot, { busy: false, video: null, audio: null, quality: null });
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
      void this.#learnKey(share, owner.device);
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

  glance(id: string) {
    if (this.status !== "connected" || id === this.glancing) return;
    const before = this.glancing;
    this.glancing = id;
    for (const screen of [before, id]) if (screen) this.#show(screen);
    this.#sendWatching();
  }

  watch(id: string) {
    if (this.status !== "connected" || this.#watched.includes(id)) return;
    if (id === this.glancing) this.glancing = "";
    this.#setWatched([...this.#watched, id]);
    this.#show(id);
    this.#sendWatching();
  }

  unwatch(id: string) {
    if (!this.#watched.includes(id)) return;
    this.#setWatched(this.#watched.filter((other) => other !== id));
    const owner = this.#participants().find((p) => p.shares.some((s) => s.id === id));
    if (owner) this.#rewatch.delete(owner.key);
    this.#show(id);
    this.#sendWatching();
  }

  /**
   * Shows or hides a share's picture. Its tracks stay until the node removes
   * them: if we watch it again before that, we aren't sent new ones.
   */
  #show(id: string) {
    if (this.#slots.some((s) => s.id === id)) return; // our own
    const owner = this.#participants().find((p) => p.shares.some((s) => s.id === id));
    const of = (kind: Share["kind"]) => owner?.shares.find((s) => s.kind === kind)?.id ?? "";
    const share = id === of("small") ? of("camera") : id;
    const { [share]: shown, ...rest } = this.streams;
    const track = (id: string) =>
      this.#incoming.get(id)?.findLast((e) => e.track.kind === "video")?.track;
    const video = track(this.#instead(share)) ?? track(share);
    if (!video || !(share === this.glancing || this.#watched.includes(share))) {
      if (shown) this.streams = rest;
    } else if (shown?.getVideoTracks()[0] !== video) {
      this.streams = { ...rest, [share]: new MediaStream([video]) };
    }
    if (owner) this.#adjust(owner.key);
  }

  /** Whose camera this is, if it's one. */
  #filmedBy(id: string) {
    return this.#others().find((p) => p.shares.some((s) => s.id === id && s.kind !== "screen"));
  }

  /** What we get for a share: if our line is too slow for a camera, the small one if it's there. */
  #instead(id: string): string {
    const small = this.#filmedBy(id)?.shares.find((s) => s.kind === "small")?.id;
    return (this.#most && small) || id;
  }

  get #wantedShares() {
    const glanced = this.glancing && !this.#watched.includes(this.glancing) ? [this.glancing] : [];
    return [...this.#watched, ...glanced].map((id) => this.#instead(id));
  }

  hideCamera(key: string, hide: boolean) {
    this.hidden = this.hidden.filter((k) => k !== key).concat(hide ? key : []);
  }

  setView(view: string) {
    if (view === this.#view) return;
    this.#view = view;
    if (view && view !== "all") this.#anySize(); // only one is large then, and that may fit
    this.#sendStatus();
  }

  // Requests to Go can overtake each other, so these go one at a time, each with
  // the newest list.
  #sendWatching() {
    void this.#requesting(async () => {
      const wanted = this.#wantedShares;
      this.#asked = wanted.join();
      if (this.#pub) await App.CallWatch(wanted);
    }).catch((error) => console.warn("watch", error));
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
      if (this.status === "connected")
        await App.CallStatus(this.muted, this.deafened, this.#view, this.#most);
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
        const hidden = kind !== "mic" && (kind !== "screen" || !this.#watched.includes(id));
        for (const { player } of this.#incoming.get(id) ?? []) {
          if (!player) continue;
          player.volume = this.volume(key, kind);
          player.silent = this.deafened || hidden;
        }
      }
    }
  }

  async setAudio(settings: Partial<AudioSettings>) {
    const before = this.audio;
    this.audio = { ...before, ...settings };
    save("sept.audio", this.audio);
    if (this.audio.output !== before.output) {
      for (const { player } of [...this.#incoming.values()].flat())
        void player?.setOutput(this.audio.output);
    }
    if (this.camera && this.audio.camera !== before.camera) {
      await this.setCamera(false);
      await this.setCamera(true);
    }
    const { output: _, camera: __, ...capture } = settings;
    if (Object.keys(capture).length === 0 || this.status === "idle") return;
    await this.#opening(async () => {
      if (this.status === "idle") return; // they hung up meanwhile
      // While a microphone is on, Chromium opens it again as it is, whatever we ask for.
      if (this.audio.input === before.input) this.#mic?.stop();
      await this.#replaceMic();
    });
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
    this.#feed();
  }

  // --- Measuring ---

  get #connections() {
    return [this.#pub, this.#sub].filter((pc) => pc !== null);
  }

  async #measureLevels() {
    const generation = this.#generation;
    const connections = this.#connections;
    const reports = await Promise.all(connections.map((pc) => pc.getStats()));
    if (generation !== this.#generation) return;
    if (this.#pub) this.#enlarge(reports[0]);
    const levels = new Map<string, number>();
    const missing = new Map<string, [samples: number, packets: number]>();
    let own = 0;
    connections.forEach((pc, i) => {
      // By line, because WebKit gives every track the name of the first.
      const tracks = new Map(pc.getTransceivers().map((t) => [t.mid, t.receiver.track.id]));
      for (const report of reports[i].values()) {
        if (report.kind !== "audio") continue;
        if (report.type === "inbound-rtp") {
          const track = tracks.get(report.mid) ?? report.trackIdentifier;
          levels.set(track, report.audioLevel ?? 0);
          const samples = report.concealedSamples - report.silentConcealedSamples;
          missing.set(track, [samples, report.packetsLost]);
        } else if (report.type === "media-source" && report.trackIdentifier === this.#mic?.id)
          own = Math.max(own, report.audioLevel ?? 0);
      }
    });
    for (const { track, player } of [...this.#incoming.values()].flat())
      if (missing.has(track.id)) player?.learn(...missing.get(track.id)!);
    const speaking: Record<string, boolean> = {};
    for (const { session, muted, shares } of this.#participants()) {
      const mic = shares.find((s) => s.kind === "mic");
      if (!mic) continue;
      const level = this.#slots.some((s) => s.id === mic.id)
        ? own
        : Math.max(
            0,
            ...(this.#incoming.get(mic.id) ?? []).map(
              ({ track, player }) => player?.level ?? levels.get(track.id) ?? 0,
            ),
          );
      speaking[session] = !muted && level > 0.015;
    }
    if (JSON.stringify(speaking) !== JSON.stringify(this.speaking)) this.speaking = speaking;
  }

  /**
   * While only voices go out, the browser takes our line for a slow one. So it begins a game with a
   * small part of its size, and can need more than ten seconds for all of it. This gives the game its
   * full size as soon as the line turns out to be fast. On a slow one nothing changes: that would be a
   * few large pictures in place of many small ones.
   */
  #enlarge(reports: RTCStatsReport) {
    const opening = [...this.#screens].filter((s) => (s.opening ?? 0) > performance.now());
    if (!opening.length) return;
    let room = 0;
    const widths = new Map<string, number>();
    for (const report of reports.values()) {
      if (report.type === "candidate-pair" && report.nominated)
        room = Math.max(room, report.availableOutgoingBitrate ?? 0);
      else if (report.type === "outbound-rtp") widths.set(report.mid, report.frameWidth ?? 0);
    }
    if (room < FAST) return;
    for (const screen of opening) {
      const line = this.#slots.find((s) => s.id === screen.id)?.line;
      const now = widths.get(line?.video?.mid ?? "");
      const { width = 0 } = line?.video?.sender.track?.getSettings() ?? {};
      if (!line?.video || !now || now > 0.9 * width) continue; // some are a pixel less than that
      screen.opening = 0;
      // The browser forgets how small it made a picture when it changes from or to "balanced".
      void limit(line.video.sender, "balanced").then(() => {
        line.quality = null; // and #feed sets what the slot has by now, until that works
        this.#feed();
      });
    }
  }

  #traffic: Traffic | null = null;

  /** The last measurement. */
  #measured: Pick<CallStats, "rtt" | "loss" | "held"> | null = null;

  async #measureTraffic() {
    const generation = this.#generation;
    const now: Traffic = { at: performance.now(), totals: new Map() };
    let rtt = 0;
    let lostUp = 0;
    let held: CallStats["held"] = "";
    for (const pc of this.#connections) {
      const total = { ...NO_TRAFFIC };
      if (pc.connectionState === "disconnected") lostUp = 1; // nothing gets through
      const film = this.#camera?.track;
      const lines = pc.getTransceivers();
      const filmed = film && lines.find((t) => t.sender.track === film)?.mid;
      for (const report of (await pc.getStats()).values()) {
        if (report.type === "candidate-pair" && report.nominated && report.currentRoundTripTime) {
          rtt = Math.max(rtt, report.currentRoundTripTime * 1000);
        } else if (report.type === "outbound-rtp") {
          total.up += report.bytesSent;
          if (!this.sharing.length || (filmed && report.mid === filmed)) continue;
          if (report.qualityLimitationReason === "bandwidth") held = "upload";
          else if (report.qualityLimitationReason === "cpu") held ||= "computer";
        } else if (report.type === "remote-inbound-rtp") {
          lostUp = Math.max(lostUp, report.fractionLost ?? 0);
        } else if (report.type === "inbound-rtp") {
          total.down += report.bytesReceived;
          total.received += report.packetsReceived;
          total.lost += report.packetsLost;
        }
      }
      now.totals.set(pc, total);
    }
    if (generation !== this.#generation) return;
    const before = this.#traffic;
    this.#traffic = now;
    if (!before) return;
    const since = { ...NO_TRAFFIC };
    for (const [pc, total] of now.totals) {
      const last = before.totals.get(pc);
      if (!last) continue;
      for (const key of Object.keys(since) as (keyof typeof since)[])
        since[key] += Math.max(0, total[key] - last[key]);
    }
    const rate = (bytes: number) => Math.round((bytes * 8) / (now.at - before.at));
    const total = since.lost + since.received;
    const missing = total ? (100 * since.lost) / total : 0;
    const loss = Math.max(100 * lostUp, missing);
    // Short trouble is normal, for instance when a screen share starts, so only
    // what lasts for two measurements counts.
    const last = this.#measured;
    this.#measured = { rtt, loss, held };
    this.stats = {
      rtt: Math.min(rtt, last?.rtt ?? rtt),
      up: rate(since.up),
      down: rate(since.down),
      loss: Math.min(loss, last?.loss ?? 0),
      held: held === last?.held ? held : "",
    };
    const old = this.#before;
    if (old && (this.stats.rtt > old.rtt + 60 || this.stats.loss > old.loss + 3)) this.#goBack();
  }

  /**
   * Our line is too slow for all pictures, and this one takes the most room. First cameras get
   * smaller, and then it goes, if it's our turn.
   */
  #giveUp(id: string, turn: boolean) {
    if (!this.#wantedShares.includes(id)) return; // it's gone already
    if (this.glancing) return this.glance(""); // before anything that someone chose to watch
    const now = performance.now();
    if (this.#before) this.#goBack();
    if (!turn) this.#patience = Math.max(this.#patience, SHARED);
    this.#largerAt = now + this.#patience;
    if (now - this.#wentBack < SETTLES) return;
    const person = this.#filmedBy(id);
    if (this.#most !== "small" && this.#watched.some((id) => this.#filmedBy(id))) {
      this.#most = person && !this.#most ? "medium" : "small";
      return this.#sendStatus();
    }
    if (!turn) return;
    if (person) this.hideCamera(person.key, true);
    else this.unwatch(id);
    this.error = person
      ? "Your connection is too slow for all cameras. You can show them again later."
      : "Your connection is too slow for this screen. You can try again later.";
  }

  /** Cameras may have any size again. */
  #anySize() {
    this.#most = "";
    this.#before = null;
    this.#patience = PATIENCE;
  }

  /** Larger cameras were too much, so the next try has to wait longer. */
  #goBack() {
    this.#most = this.#before!.most;
    this.#before = null;
    this.#wentBack = performance.now();
    this.#patience *= 4;
    this.#largerAt = this.#wentBack + this.#patience;
    this.#sendStatus();
  }

  /** Asks for larger cameras after a while, as most trouble is over by then. */
  #tryLarger() {
    const at = performance.now();
    if (this.#before && at - this.#before.at > PATIENCE) this.#before = null;
    if (!this.#most || at < this.#largerAt) return;
    this.#before = { at, most: this.#most, rtt: this.stats.rtt, loss: this.stats.loss };
    this.#most = this.#most === "small" ? "medium" : "";
    this.#largerAt = at + this.#patience;
    this.#sendStatus();
  }

  dismissError() {
    this.error = "";
  }
}

export const call: CallEngine = new Call();
