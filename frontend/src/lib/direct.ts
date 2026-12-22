import * as App from "../../bindings/github.com/piheta/sept/internal/app/app";
import type { TransformOptions } from "./e2ee.worker";
import { feed, preferCodecs, queue, tuneSound, type Incoming, type Line, type Slot } from "./media";
import type { Player } from "./player";

/** How long a connection may take to open, be silent, and rest after it failed. */
const OPENING = 8_000;
const SILENCE = 3_000;
const REST = 10_000;
/** How long our sound may take to arrive, and without how much of theirs we say it doesn't. */
const ARRIVING = 5_000;
const MISSING = 2_000;
/** How long we keep a connection that we give up, so that both sides can switch to the node. */
const PARTING = 2_500;

/** More screens and cameras than anyone shares at once. */
const MAX_LINES = 10;

/**
 * Go handles what we ask of it side by side. These depend on the order: a new
 * tunnel closes the one before, and a signal replaces earlier ones.
 */
const inOrder = queue();

/** What two people keep telling each other over their connection. */
interface News {
  /** The ids of the sender's slots, in the order of the lines. */
  lines: string[];
  /** The screens and cameras the sender wants to see, from anyone. */
  watching: string[];
  /** Whether to play what comes over this connection, or what comes from the node. */
  listen: boolean;
  /** Whether the sender gets our news, and wants to be reached this way. */
  hears: boolean;
  /** Whether the sender gets our sound this way. */
  gets: boolean;
  /** Whether the sender is in the call on the node as well. */
  node: boolean;
}

/** Sets up a connection. These go from app to app, see App.CallTell. */
type Signal =
  { type: "ready" } | { type: "offer" | "answer"; id: string; lines: string[]; sdp: string };

/** The call that a connection is part of. */
export interface Host {
  slots(): readonly Slot[];
  watching(): string[];
  onNode(): boolean;
  /** Whether others may stop sending to us through the node. */
  willing(): boolean;
  learnKey(share: string, sender: string): Promise<void>;
  transform(
    target: RTCRtpSender | RTCRtpReceiver,
    op: TransformOptions["op"],
    share: string,
    kind: string,
  ): void;
  play(receiver: RTCRtpReceiver): Player;
  /** Called when something about a connection is different. */
  changed(): void;
}

/**
 * The connection to the web view of one other person in the call, without the
 * node in between. The two apps carry its packets, see OpenTunnel in Go.
 *
 * It has a line for the microphone and one for every screen and camera, in both directions.
 * They are all set up in advance, so most changes only take a message. If it
 * breaks, it keeps trying again until it's closed.
 */
export class Peer {
  /** Their microphone, screens and camera by share id, also while they don't send them. */
  readonly incoming = new Map<string, Incoming[]>();
  pc: RTCPeerConnection | null = null;
  news: News | null = null;

  /** Names the attempt, so that what belongs to an earlier one can be ignored. */
  #id = "";
  #resting = false;
  /** When we give up on this attempt, or end the rest. */
  #deadline = 0;
  #channel: RTCDataChannel | null = null;
  #lines: Line[] = [];
  /** The ids of the shares that the other side knows the lines of, and we of theirs. */
  #ours: string[] = [];
  #theirs: string[] = [];
  #addresses: string[] = [];
  #queue = queue();
  #negotiating = false;
  #answered: ((answer: Signal & { type: "answer" | "offer" }) => void) | null = null;
  #listen = false;
  #said = "";
  /** When we close a connection that we have given up. */
  #parting = Infinity;
  /** Since when our microphone goes this way. */
  #sending = Infinity;
  /** The packets of theirs that arrived, and when we last noticed more. */
  #packets = 0;
  #arrived = -Infinity;

  /** Only one of the two makes offers, so they never cross. */
  constructor(
    readonly key: string,
    readonly offers: boolean,
    readonly host: Host,
  ) {
    this.#start();
  }

  /** Whether we hear from them. */
  get live() {
    return (
      this.news !== null &&
      this.#channel?.readyState === "open" &&
      performance.now() < this.#deadline
    );
  }

  /** Whether we hear from them, and they are happy to hear from us. */
  get hears() {
    return this.live && this.news!.hears && this.#parting === Infinity;
  }

  /**
   * Whether our sound arrives. An open connection doesn't prove that it does, so
   * nobody should rely on this one before that.
   */
  get gets() {
    const mic = this.host.slots()[0]?.audio;
    const audible = mic?.readyState === "live" && !mic.muted; // or there is nothing to get
    return this.live && (!audible || this.news!.gets);
  }

  #start() {
    if (this.offers) {
      this.#open(crypto.randomUUID());
      this.#offer();
    } else {
      this.close();
      this.#deadline = performance.now() + OPENING;
      this.#tell({ type: "ready" });
    }
  }

  close() {
    this.pc?.close();
    this.pc = this.news = this.#channel = this.#answered = null;
    for (const entries of this.incoming.values()) for (const { player } of entries) player?.close();
    this.incoming.clear();
    this.#id = this.#said = "";
    this.#lines = [];
    this.#ours = [];
    this.#theirs = [];
    this.#queue = queue();
    this.#negotiating = this.#resting = false;
    this.#sending = this.#parting = Infinity;
    this.#packets = 0;
    this.#arrived = -Infinity;
  }

  #rest() {
    this.close();
    this.#resting = true;
    this.#deadline = performance.now() + REST;
    this.host.changed();
  }

  /** Call this regularly. */
  tick() {
    const now = performance.now();
    if (this.#resting && now > this.#deadline) {
      this.#start();
    } else if (now > Math.min(this.#deadline, this.#parting)) {
      this.#rest();
    } else if (this.live && !this.gets && now - this.#sending > ARRIVING) {
      if (!this.host.onNode()) {
        this.#start();
      } else if (this.#parting === Infinity) {
        console.warn("direct call", "our sound doesn't arrive");
        this.#parting = now + PARTING;
        this.host.changed();
      }
    }
    this.#say(true);
    void this.#count();
  }

  /** Finds out whether their sound arrives. */
  async #count() {
    const id = this.#id;
    const mid = this.#lines[0]?.audio.mid;
    if (!this.pc || !mid) return;
    for (const report of (await this.pc.getStats()).values()) {
      if (report.type !== "inbound-rtp" || report.mid !== mid || id !== this.#id) continue;
      if (report.packetsReceived <= this.#packets) continue;
      this.#packets = report.packetsReceived;
      this.#arrived = performance.now();
      this.#say(false);
    }
  }

  /** Decides whether our shares go this way, and whether the other side plays them. */
  steer(send: boolean, listen: boolean) {
    this.#listen = listen;
    const slots = this.host.slots();
    if (!send || !this.live || !this.#lines.length) this.#sending = Infinity;
    else if (this.#sending === Infinity) this.#sending = performance.now();
    this.#lines.forEach((line, i) => {
      const slot = slots[i];
      const wanted =
        send &&
        this.live &&
        slot?.busy &&
        (slot.kind === "mic" || this.news!.watching.includes(slot.id));
      feed(line, wanted ? slot : null).catch(() => {}); // closed meanwhile
    });
    const different =
      Math.min(slots.length, MAX_LINES) !== this.#ours.length ||
      this.news?.lines.length !== this.#theirs.length;
    if (this.offers && this.live && different && !this.#negotiating) this.#offer();
    this.#say(false);
  }

  #say(again: boolean) {
    if (this.#channel?.readyState !== "open") return;
    const news: News = {
      lines: this.host.slots().map((s) => s.id),
      watching: this.host.watching(),
      listen: this.#listen,
      hears: this.live && this.host.willing() && this.#parting === Infinity,
      gets: performance.now() - this.#arrived < MISSING,
      node: this.host.onNode(),
    };
    const text = JSON.stringify(news);
    if (text === this.#said && !again) return;
    this.#said = text;
    this.#channel.send(text);
  }

  // --- Setting up ---

  #tell(signal: Signal) {
    inOrder(() => App.CallTell(this.key, JSON.stringify(signal))).catch((error) =>
      console.warn("set up direct call", error),
    );
  }

  /** Takes a message from the other side's #tell. */
  hear(data: string) {
    const signal = JSON.parse(data) as Signal;
    if (signal.type === "ready") {
      if (this.offers) this.#start();
    } else if (signal.type === "answer") {
      if (signal.id === this.#id) this.#answered?.(signal);
    } else if (!this.offers) {
      if (signal.id !== this.#id) this.#open(signal.id);
      this.#run(() => this.#answer(signal.lines, signal.sdp));
    }
  }

  /** Does the steps of an attempt one by one, unless it's over. */
  #run(task: () => Promise<void>) {
    const id = this.#id;
    this.#queue(async () => {
      if (id === this.#id) await task();
    }).catch((error) => {
      if (id !== this.#id) return;
      console.warn("direct call", error);
      this.#rest();
    });
  }

  #open(id: string) {
    this.close();
    this.#id = id;
    this.#deadline = performance.now() + OPENING;
    this.#run(async () => {
      const addresses = await inOrder(async () => id === this.#id && App.CallTunnel(this.key));
      if (id !== this.#id) return;
      this.#addresses = addresses || [];
      const pc = (this.pc = new RTCPeerConnection({ bundlePolicy: "max-bundle" }));
      const channel = (this.#channel = pc.createDataChannel("news", { negotiated: true, id: 0 }));
      channel.onopen = () => this.host.changed();
      channel.onclose = () => id === this.#id && this.host.changed();
      channel.onmessage = ({ data }) => {
        if (id !== this.#id) return;
        const news = JSON.parse(data) as News;
        if (!Array.isArray(news.lines) || !Array.isArray(news.watching)) return;
        news.lines = news.lines.slice(0, MAX_LINES);
        this.news = news;
        this.#deadline = performance.now() + SILENCE;
        this.host.changed();
      };
    });
  }

  #offer() {
    this.#negotiating = true;
    this.#run(async () => {
      const id = this.#id;
      const pc = this.pc!;
      const wanted = Math.max(this.host.slots().length, this.news?.lines.length ?? 0);
      const count = Math.min(wanted, MAX_LINES);
      while (this.#lines.length < count) {
        const video = this.#lines.length ? pc.addTransceiver("video") : null;
        if (video) preferCodecs(video);
        this.#lines.push({ video, audio: pc.addTransceiver("audio") });
      }
      const lines = this.#encryptOurs();
      const { sdp: ours } = await pc.createOffer();
      await pc.setLocalDescription({ type: "offer", sdp: tuneSound(ours!, soundOf) });
      const answer = new Promise<{ lines: string[]; sdp: string }>(
        (resolve) => (this.#answered = resolve),
      );
      this.#tell({ type: "offer", id, lines, sdp: bare(pc.localDescription!.sdp) });
      const { lines: theirs, sdp } = await answer;
      await this.#decryptTheirs(theirs);
      if (id !== this.#id) return;
      await this.#accept(pc, { type: "answer", sdp });
      this.#negotiating = false;
      this.host.changed();
    });
  }

  async #answer(theirs: string[], sdp: string) {
    const id = this.#id;
    const pc = this.pc!;
    await this.#accept(pc, { type: "offer", sdp });
    // In the order in which the other side added them.
    const added = pc.getTransceivers();
    for (let i = this.#lines.length; 2 * i < added.length; i++) {
      const video = i ? added[2 * i - 1] : null;
      const audio = added[2 * i];
      if (video) {
        video.direction = "sendrecv";
        preferCodecs(video);
      }
      audio.direction = "sendrecv";
      this.#lines.push({ video, audio });
    }
    const lines = this.#encryptOurs();
    await this.#decryptTheirs(theirs);
    if (id !== this.#id) return;
    const { sdp: ours } = await pc.createAnswer();
    await pc.setLocalDescription({ type: "answer", sdp: tuneSound(ours!, soundOf) });
    this.#tell({ type: "answer", id, lines, sdp: bare(pc.localDescription!.sdp) });
    this.host.changed();
  }

  async #accept(pc: RTCPeerConnection, { type, sdp }: { type: "offer" | "answer"; sdp: string }) {
    const first = !pc.remoteDescription;
    await pc.setRemoteDescription({ type, sdp: tuneSound(sdp, soundOf) });
    if (!first) return;
    for (const address of this.#addresses) {
      const [ip, port] = address.split(":");
      const candidate = `candidate:1 1 udp 2113937151 ${ip} ${port} typ host`;
      await pc.addIceCandidate({ candidate, sdpMLineIndex: 0 });
    }
  }

  // Encryption is set up before the description that lets frames through.

  #encryptOurs(): string[] {
    const ids = this.host.slots().map((s) => s.id);
    this.#lines.forEach(({ video, audio }, i) => {
      if (i >= ids.length || i < this.#ours.length) return;
      this.host.transform(audio.sender, "encrypt", ids[i], "audio");
      if (video) this.host.transform(video.sender, "encrypt", ids[i], "video");
    });
    // More lines than we have now come with the next offer.
    return (this.#ours = ids.slice(0, this.#lines.length));
  }

  async #decryptTheirs(ids: string[]) {
    for (let i = this.#theirs.length; i < Math.min(ids.length, this.#lines.length); i++) {
      const id = ids[i];
      const { video, audio } = this.#lines[i];
      this.#theirs.push(id);
      this.host.transform(audio.receiver, "decrypt", id, "audio");
      const { track } = audio.receiver;
      const entries: Incoming[] = [{ track, player: this.host.play(audio.receiver) }];
      if (video) {
        this.host.transform(video.receiver, "decrypt", id, "video");
        entries.push({ track: video.receiver.track, player: null });
      }
      this.incoming.set(id, entries);
      await this.host.learnKey(id, this.key);
    }
  }
}

/** Without the addresses: the only way to the other web view is through the two apps. */
/** The first line is the microphone, see `Line`. */
const soundOf = (_: unknown, index: number) => (index ? "screen" : "voice");

const bare = (sdp: string) => sdp.replace(/^a=(candidate|end-of-candidates).*\r\n/gm, "");
