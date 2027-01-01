import type {
  AudioSettings,
  CallEngine,
  CallStats,
  CallStatus,
  Participant,
  Share,
  ShareQuality,
} from "../types";
import { changed } from "./backend";
import { me, state as world } from "./data";
import { drawScreen, kindOf } from "./screen";

function fakeScreen(kind: number): MediaStream {
  const canvas = document.createElement("canvas");
  canvas.width = 1280;
  canvas.height = 720;
  const g = canvas.getContext("2d")!;
  let frame = 0;
  const draw = () => drawScreen(g, kind, frame++);
  draw();
  const timer = setInterval(draw, 66);
  const stream = canvas.captureStream(15);
  stream.getTracks()[0].addEventListener("ended", () => clearInterval(timer));
  return stream;
}

/** Draws someone in front of a wall. One of them films with a phone. */
function fakeCamera(id: string): MediaStream {
  const seed = [...id].reduce((sum, c) => (sum * 31 + c.charCodeAt(0)) % 9973, 7);
  const canvas = document.createElement("canvas");
  const upright = id.includes("Kaja");
  const w = (canvas.width = upright ? 720 : 1280);
  const h = (canvas.height = upright ? 1280 : 720);
  const g = canvas.getContext("2d")!;
  const pick = (colours: string[], n: number) => colours[Math.floor(seed / n) % colours.length];
  const wall = pick(["#8fa3ad", "#b7a48c", "#5d6b7e", "#c9c3b6", "#7f8f79", "#94808c"], 1);
  const skin = pick(["#f0c9a4", "#c98f66", "#8a5a3c", "#e6b48c"], 3);
  const hair = pick(["#2b211c", "#7a4a26", "#d9b46a", "#4a4a52", "#a13d2d"], 5);
  const top = pick(["#33506b", "#7b3f4a", "#3f6b52", "#d8d3c8", "#40384f"], 7);
  let frame = seed;
  const ellipse = (colour: string, x: number, y: number, rx: number, ry: number) => {
    g.fillStyle = colour;
    g.beginPath();
    g.ellipse(x, y, rx, ry, 0, 0, 2 * Math.PI);
    g.fill();
  };
  const draw = () => {
    frame++;
    g.fillStyle = wall;
    g.fillRect(0, 0, w, h);
    g.fillStyle = "rgb(255 255 255 / 0.25)"; // a picture on the wall
    g.fillRect(w * (seed % 2 ? 0.08 : 0.72), h * 0.12, w * 0.2, h * 0.26);
    const x = w / 2 + Math.sin(frame / 22) * 16;
    const y = h * 0.47 + Math.sin(frame / 13) * 6;
    ellipse(top, x, h * 1.02, 330, 250);
    g.fillStyle = skin;
    g.fillRect(x - 48, y + 90, 96, 130);
    ellipse(hair, x, y - 28, 142, 168);
    ellipse(skin, x, y + 16, 118, 146);
    ellipse("#20242a", x - 42, y + 4, 9, 11);
    ellipse("#20242a", x + 42, y + 4, 9, 11);
    ellipse("#8c3b3b", x, y + 78, 30, 5 + 6 * Math.abs(Math.sin(frame / 4)));
  };
  draw();
  const stream = canvas.captureStream(15);
  const timer = setInterval(() => {
    if (stream.active) draw();
    else clearInterval(timer);
  }, 66);
  return stream;
}

const mode = new URLSearchParams(location.search);

class MockCall implements CallEngine {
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
  camera = $state(false);
  stats = $state<CallStats>({ rtt: 0, up: 0, down: 0, loss: 0, held: "" });
  audio = $state<AudioSettings>({
    input: "",
    output: "",
    noiseSuppression: true,
    echoCancellation: true,
    autoGain: true,
    camera: "",
  });

  #volumes = $state<Record<string, number>>({});
  #timer: ReturnType<typeof setInterval> | undefined;
  #next = 0;
  /** The same as `watching`, see Call. */
  #watched: string[] = [];

  #people(): Participant[] {
    return (
      world.servers.find((s) => s.id === this.server)?.calls.find((c) => c.channel === this.channel)
        ?.participants ?? []
    );
  }

  #self(): Participant | undefined {
    return this.#people().find((p) => p.key === me.key);
  }

  async join(server: string, channel: string) {
    if (this.status !== "idle") void this.leave(); // at once, so nobody sees us in no call
    Object.assign(this, { server, channel, status: "connecting", error: "", hidden: [] });
    await new Promise((r) => setTimeout(r, 350));
    if (mode.has("nomic")) {
      Object.assign(this, { status: "idle", server: "", channel: "" });
      this.error =
        "Sept can't use your microphone. Allow it in System Settings → Privacy & Security.";
      throw new Error("microphone access was denied");
    }
    const target = world.servers.find((s) => s.id === server)!;
    if (!target.online) {
      Object.assign(this, { status: "idle", server: "", channel: "" });
      throw new Error(`${target.node} isn't reachable right now`);
    }
    let active = target.calls.find((c) => c.channel === channel);
    if (!active) target.calls.push((active = { channel, participants: [] }));
    active.participants.push({
      session: "s-me",
      key: me.key,
      device: me.device,
      muted: this.muted,
      deafened: this.deafened,
      view: "",
      most: "",
      shares: [{ id: "s-me-mic", kind: "mic" }],
    });
    this.status = "connected";
    changed();
    this.#timer = setInterval(() => this.#tick(), 700);
    this.#tick();
  }

  #tick() {
    const speaking: Record<string, boolean> = {};
    this.#people().forEach(
      (p, i) => (speaking[p.session] = !p.muted && (i === this.#next % 7 || i === 4)),
    );
    this.#next++;
    this.speaking = speaking;
    const cameras = this.watching.filter((id) => id.endsWith("-camera")).length;
    const screens = this.watching.length - cameras + (this.glancing ? 1 : 0);
    this.stats = {
      rtt: (mode.has("slow") ? 180 : 17) + (this.#next % 4),
      up: 42 + this.sharing.length * 3400 + (this.camera ? 350 : 0),
      down: 260 + screens * 3650 + cameras * 350,
      loss: mode.has("lossy") ? 12 : 0.1,
      held: mode.has("slow") && this.sharing.length ? "upload" : "",
    };
  }

  async leave() {
    clearInterval(this.#timer);
    this.#watched = [];
    for (const s of Object.values(this.streams)) s.getTracks().forEach((t) => t.stop());
    for (const server of world.servers) {
      for (const c of server.calls) c.participants = c.participants.filter((p) => p.key !== me.key);
      server.calls = server.calls.filter((c) => c.participants.length);
    }
    Object.assign(this, {
      status: "idle",
      server: "",
      channel: "",
      speaking: {},
      streams: {},
      watching: [],
      glancing: "",
      sharing: [],
      camera: false,
    });
    changed();
  }

  setMuted(muted: boolean) {
    this.muted = muted;
    if (!muted) this.deafened = false;
    this.#sync();
  }

  setDeafened(deafened: boolean) {
    this.deafened = deafened;
    this.muted = deafened;
    this.#sync();
  }

  #sync() {
    const self = this.#self();
    if (!self) return;
    self.muted = this.muted;
    self.deafened = this.deafened;
    changed();
  }

  async share(_quality: ShareQuality) {
    const id = `s-me-screen${this.#next++}`;
    this.streams = { ...this.streams, [id]: fakeScreen(0) };
    this.sharing = [...this.sharing, id];
    this.#self()?.shares.push({ id, kind: "screen" });
    changed();
  }

  async stopShare(id: string) {
    this.#drop(id);
    this.sharing = this.sharing.filter((s) => s !== id);
    const self = this.#self();
    if (self) self.shares = self.shares.filter((s) => s.id !== id);
    changed();
  }

  async setCamera(on: boolean) {
    const id = "s-me-camera";
    this.camera = on;
    this.#drop(id);
    const self = this.#self();
    if (self) self.shares = self.shares.filter((s) => s.id !== id);
    if (on) {
      this.streams = { ...this.streams, [id]: fakeCamera(id) };
      self?.shares.push({ id, kind: "camera" });
    }
    changed();
  }

  hideCamera(key: string, hide: boolean) {
    this.hidden = this.hidden.filter((k) => k !== key).concat(hide ? key : []);
  }

  setView() {}

  glance(id: string) {
    const before = this.glancing;
    if (this.status !== "connected" || id === before) return;
    this.glancing = id;
    if (before && !this.#watched.includes(before)) this.#drop(before);
    if (id) this.#bring(id);
  }

  watch(id: string) {
    if (this.#watched.includes(id)) return;
    this.watching = this.#watched = [...this.#watched, id];
    if (id === this.glancing) this.glancing = "";
    this.#bring(id);
  }

  #bring(id: string) {
    setTimeout(() => {
      if (!(id === this.glancing || this.watching.includes(id)) || this.streams[id]) return;
      const stream = id.endsWith("-camera") ? fakeCamera(id) : fakeScreen(kindOf(id));
      this.streams = { ...this.streams, [id]: stream };
    }, 500);
  }

  unwatch(id: string) {
    if (!this.#watched.includes(id)) return;
    this.watching = this.#watched = this.#watched.filter((w) => w !== id);
    this.#drop(id);
  }

  #drop(id: string) {
    this.streams[id]?.getTracks().forEach((t) => t.stop());
    const { [id]: _, ...rest } = this.streams;
    this.streams = rest;
  }

  volume(key: string, of: Share["kind"]) {
    return this.#volumes[`${key}/${of}`] ?? 1;
  }
  setVolume(key: string, of: Share["kind"], volume: number) {
    this.#volumes[`${key}/${of}`] = volume;
  }

  async setAudio(settings: Partial<AudioSettings>) {
    Object.assign(this.audio, settings);
  }

  async devices() {
    const device = (kind: MediaDeviceKind, deviceId: string, label: string) =>
      ({ kind, deviceId, label, groupId: "", toJSON: () => ({}) }) as MediaDeviceInfo;
    return {
      inputs: [
        device("audioinput", "a", "MacBook Pro Microphone"),
        device("audioinput", "b", "Scarlett Solo USB"),
      ],
      outputs: [device("audiooutput", "c", "MacBook Pro Speakers"), device("audiooutput", "d", "")],
      cameras: [device("videoinput", "e", "FaceTime HD Camera")],
    };
  }

  dismissError() {
    this.error = "";
  }
}

const engine = new MockCall();
Object.assign(window, { mockCall: engine });
export const call: CallEngine = engine;
