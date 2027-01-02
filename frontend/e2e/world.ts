// Real apps, built without a window, on a real node. Each person has an app of their
// own, and a page in a headless browser that is used the way a person would.
import { test as base, chromium, expect, type Browser, type Page } from "@playwright/test";
import { spawn, type ChildProcess } from "node:child_process";
import { createSocket, type Socket } from "node:dgram";
import { once } from "node:events";
import { mkdirSync, mkdtempSync, openSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { resolve } from "node:path";

export const bin = process.env.SEPT_BIN ?? resolve(import.meta.dirname, "../../bin");

export const program = (name: string) =>
  `${bin}/${name}${process.platform === "win32" ? ".exe" : ""}`;

/** What the page's sounds are, by their notes, see lib/sounds.ts. */
const TUNES: Record<string, string> = {
  "440,660": "join",
  "660,440": "leave",
  "880,660,880": "live",
  "440,330,220": "hangup",
};

declare global {
  interface Window {
    connections: RTCPeerConnection[];
    /** What the page plays sound with, apart from its elements. */
    contexts: AudioContext[];
    /** Every microphone that was opened, also those that are off again. */
    microphones: MediaStreamTrack[];
    /** Which ones the computer has, its default first. Empty for what Chromium makes up. */
    plugged: string[];
    /** Whether the next screen comes with sound, and whether a lot happens on it. */
    loud: boolean;
    busy: boolean;
    /** Whether screens are higher than wide, also in the middle of sharing one. */
    tall: boolean;
    tunes: number[][];
  }
}

/** A line to the node that can be bad. */
class Line {
  /** How much of what the node sends gets lost, from 0 to 1. With 1, nothing gets through at all. */
  loss = 0;
  /** How many of every twenty packets never reach the node. They are lost in a row, as on Wi-Fi. */
  gap = 0;
  /** What fits through in kbit/s. The rest is lost. */
  speed = Infinity;
  /** How long nothing arrives every two seconds, in ms, as on bad Wi-Fi. Then all comes at once. */
  pause = 0;
  #sent = 0;
  #room = 0;
  #at = 0;
  readonly #socket = createSocket("udp4");
  readonly #ways = new Map<number, Socket>();

  constructor(
    readonly port: number,
    node: number,
  ) {
    this.#socket.bind(port, "127.0.0.1");
    this.#socket.on("message", (packet, { port: from }) => {
      let way = this.#ways.get(from);
      if (!way) {
        this.#ways.set(from, (way = createSocket("udp4")));
        way.on("message", (answer) => {
          if (!this.#fits(answer.length)) return;
          const wait = this.pause - (performance.now() % 2000);
          setTimeout(
            () => {
              if (Math.random() >= this.loss) this.#socket.send(answer, from, "127.0.0.1");
            },
            Math.max(0, wait),
          );
        });
      }
      if (this.loss < 1 && this.#sent++ % 20 >= this.gap) way.send(packet, node, "127.0.0.1");
    });
  }

  /** It holds what arrives within a fifth of a second. */
  #fits(bytes: number) {
    if (this.speed === Infinity) return true;
    const now = performance.now();
    const most = this.speed * 25;
    this.#room = Math.min(most, this.#room + ((now - this.#at) * this.speed) / 8);
    this.#at = now;
    if (bytes > this.#room) return false;
    this.#room -= bytes;
    return true;
  }

  close() {
    this.loss = 1; // for what still waits
    for (const socket of [this.#socket, ...this.#ways.values()]) socket.close();
  }
}

/** Runs in the page before anything else does. */
function prepare({ udp, port }: { udp: boolean; port: number }) {
  // Headless browsers have no screen to share, so there's a moving picture instead.
  navigator.mediaDevices.getDisplayMedia = async () => {
    const canvas = Object.assign(document.createElement("canvas"), { width: 1280, height: 720 });
    const g = canvas.getContext("2d")!;
    let x = 0;
    setInterval(() => {
      const [width, height] = window.tall ? [720, 1280] : [1280, 720];
      if (canvas.width !== width) Object.assign(canvas, { width, height });
      g.fillStyle = "#224";
      g.fillRect(0, 0, width, height);
      g.fillStyle = "#fff";
      g.fillRect((x += 9) % 1280, 240, 160, 240);
      for (let i = 0; window.busy && i < 400; i++) {
        g.fillStyle = `hsl(${Math.random() * 360} 80% 50%)`;
        g.fillRect(Math.random() * 1280, Math.random() * 720, 40, 40);
      }
    }, 50);
    const stream = canvas.captureStream(20);
    if (window.loud) {
      // Noise, and only on the left, to tell stereo from mono.
      const context = new AudioContext();
      const noise = context.createBuffer(2, context.sampleRate, context.sampleRate);
      const left = noise.getChannelData(0);
      for (let i = 0; i < left.length; i++) left[i] = Math.random() - 0.5;
      const source = new AudioBufferSourceNode(context, { buffer: noise, loop: true });
      const out = context.createMediaStreamDestination();
      source.connect(out);
      source.start();
      stream.addTrack(out.stream.getAudioTracks()[0]);
    }
    return stream;
  };

  // Real microphones and cameras take a moment to open, and a lot can happen in it.
  const open = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
  window.microphones = [];
  navigator.mediaDevices.getUserMedia = async (wanted) => {
    await new Promise((done) => setTimeout(done, 500));
    if (!wanted?.audio || !window.plugged.length) {
      const stream = await open(wanted);
      window.microphones.push(...stream.getAudioTracks());
      return stream;
    }
    const { ideal } = Object((wanted.audio as MediaTrackConstraints).deviceId);
    const id = window.plugged.find((name) => name === ideal) ?? window.plugged[0];
    const stream = await open({ audio: true });
    const [track] = stream.getAudioTracks();
    track.getSettings = () => ({ deviceId: id, groupId: id });
    window.microphones.push(track);
    // A Mac says that its devices changed when a microphone starts.
    navigator.mediaDevices.dispatchEvent(new Event("devicechange"));
    return stream;
  };
  window.plugged = [];
  const list = navigator.mediaDevices.enumerateDevices.bind(navigator.mediaDevices);
  const microphone = (id: string) => ({ kind: "audioinput", deviceId: id, groupId: id, label: id });
  navigator.mediaDevices.enumerateDevices = async () =>
    window.plugged.length ? (window.plugged.map(microphone) as MediaDeviceInfo[]) : list();

  window.connections = [];
  window.RTCPeerConnection = class extends RTCPeerConnection {
    constructor(config?: RTCConfiguration) {
      super(config);
      window.connections.push(this);
    }
    override setRemoteDescription(to: RTCSessionDescriptionInit) {
      if (udp && !port) return super.setRemoteDescription(to);
      // Without the node's UDP addresses, only TCP is left. A line of our own is one of them,
      // but with another port.
      const local = /^(a=candidate:\S+ \d udp \d+ 127\.0\.0\.1) \d+/i;
      const wanted = port ? local : /^a=candidate:\S+ \d tcp /i;
      const lines = to.sdp!.split("\r\n").filter((l) => !/^a=candidate/.test(l) || wanted.test(l));
      const sdp = lines.map((l) => l.replace(local, `$1 ${port}`)).join("\r\n");
      return super.setRemoteDescription({ type: to.type, sdp });
    }
  };

  // WebKit can't replace the transform of a receiver: once the first is garbage collected,
  // it plays what arrives without decrypting it, which is loud noise.
  const { set } = Object.getOwnPropertyDescriptor(RTCRtpReceiver.prototype, "transform")!;
  const decrypted = new WeakSet<RTCRtpReceiver>();
  Object.defineProperty(RTCRtpReceiver.prototype, "transform", {
    set(this: RTCRtpReceiver, transform) {
      if (decrypted.has(this)) reportError(new Error("A receiver got a second transform."));
      decrypted.add(this);
      set!.call(this, transform);
    },
  });

  window.contexts = [];
  window.AudioContext = class extends AudioContext {
    constructor(options?: AudioContextOptions) {
      super(options);
      window.contexts.push(this);
    }
  };

  window.tunes = [];
  let tune: number[] | undefined;
  const start = OscillatorNode.prototype.start;
  OscillatorNode.prototype.start = function (at) {
    if (!tune) {
      window.tunes.push((tune = []));
      queueMicrotask(() => (tune = undefined));
    }
    tune.push(this.frequency.value);
    start.call(this, at);
  };
}

/** The number that the page calls a method of Desktop by, or one of App. */
export function methodOf(name: string, where: "desktop" | "app" = "desktop"): number {
  const bindings = `bindings/github.com/piheta/sept/internal/${where}/${where}.ts`;
  const made = new RegExp(`${name}\\([^}]*ByID\\((\\d+)`).exec(readFileSync(bindings, "utf8"));
  return Number(made![1]);
}

/** How much a page covers at most of what is behind its corners, and at least at its edges, up to 255. */
export async function covers(page: Page): Promise<number[]> {
  const picture = await page.screenshot({ omitBackground: true });
  return page.evaluate(async (base64) => {
    const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
    const bitmap = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
    const g = new OffscreenCanvas(bitmap.width, bitmap.height).getContext("2d")!;
    g.drawImage(bitmap, 0, 0);
    const at = (x: number, y: number) => g.getImageData(x, y, 1, 1).data[3];
    const [right, bottom] = [bitmap.width - 1, bitmap.height - 1];
    const [x, y] = [right >> 1, bottom >> 1];
    return [
      Math.max(at(0, 0), at(right, 0), at(0, bottom), at(right, bottom)),
      Math.min(at(x, 0), at(x, bottom), at(0, y), at(right, y)),
    ];
  }, picture.toString("base64"));
}

export class Person {
  constructor(
    readonly name: string,
    readonly page: Page,
    /** Their line to the node, if it can be bad. */
    readonly line?: Line,
  ) {}

  button(name: string | RegExp) {
    return this.page.getByRole("button", { name, exact: true });
  }

  channel(name: string) {
    const label = new RegExp(`^${name}`);
    return this.page.getByRole("complementary").getByRole("button", { name: label }).first();
  }

  /** Someone's tile in the call view. */
  tile(who: string) {
    const name = new RegExp(`^${who}(,|$)`);
    return this.page.locator("[data-tile]").getByRole("button", { name });
  }

  /** Picks something from the list of a field. */
  async choose(field: string, what: string) {
    await this.page.getByRole("combobox", { name: field }).click();
    await this.page.getByRole("option", { name: what }).click();
  }

  async openPage(server = "Den") {
    await this.button(`${server}'s page`).first().click();
  }

  /** Removes someone from a server of ours, which gives it a new key. */
  async remove(who: string, server = "Den") {
    await this.openPage(server);
    await this.button(who).first().click();
    await this.page.getByRole("menuitem", { name: `Remove from ${server}` }).click();
    await this.page.getByRole("dialog").getByRole("button", { name: "Remove" }).click();
    await expect(this.page.getByText(`${who} is out of ${server}.`)).toBeVisible();
  }

  async newChannel(server = "Den") {
    await this.button(server).click({ button: "right" });
    await this.page.getByRole("menuitem", { name: "New channel" }).click();
  }

  async newVoiceChannel(name: string) {
    await this.newChannel();
    const dialog = this.page.getByRole("dialog");
    await dialog.getByRole("textbox").fill(name);
    await dialog.getByText("Voice").click();
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(this.channel(name)).toBeVisible();
  }

  async join(channel = "Lounge") {
    await this.channel(channel).click();
    await expect(this.button("Leave call")).toBeVisible();
    await expect(this.button("Share your screen")).toBeEnabled();
  }

  async leave() {
    await this.button("Leave call").click();
    await expect(this.button("Leave call")).toBeHidden();
  }

  async share({ sound = false, busy = false, as = "Balanced" } = {}) {
    await this.page.evaluate((wanted) => Object.assign(window, wanted), { loud: sound, busy });
    await this.button("Share your screen").click();
    await this.page.getByRole("menuitem", { name: as }).click();
    await expect(this.button("Share another screen")).toBeVisible();
  }

  async stopSharing() {
    await this.button("Share another screen").click();
    await this.page.getByRole("menuitem", { name: "Stop sharing" }).click();
    await expect(this.button("Share your screen")).toBeVisible();
  }

  /**
   * How many others can be heard. It counts what comes out after decrypting, where the
   * beeps of the made-up microphones are: a wrong key gives silence.
   */
  async hearing(): Promise<number> {
    const read = () =>
      this.page.evaluate(async () => {
        const energy: Record<string, number> = {};
        for (const [i, connection] of window.connections.entries()) {
          if (connection.connectionState !== "connected") continue;
          for (const s of (await connection.getStats()).values())
            if (s.type === "inbound-rtp" && s.kind === "audio")
              energy[`${i} ${s.id}`] = s.totalAudioEnergy ?? 0;
        }
        return energy;
      });
    const before = await read();
    await this.page.waitForTimeout(2500);
    const after = await read();
    return Object.keys(after).filter((id) => after[id] - (before[id] ?? 0) > 1e-4).length;
  }

  /** How many packets of sound arrive in a second, from everyone together. */
  async packets(): Promise<number> {
    const read = () =>
      this.page.evaluate(async () => {
        let packets = 0;
        for (const connection of window.connections)
          for (const s of (await connection.getStats()).values())
            if (s.type === "inbound-rtp" && s.kind === "audio") packets += s.packetsReceived;
        return packets;
      });
    const before = await read();
    await this.page.waitForTimeout(1000);
    return (await read()) - before;
  }

  /** How much of each sound that arrives the browser has to keep in store, in ms. */
  stores(): Promise<(number | null)[]> {
    return this.page.evaluate(() =>
      window.connections
        .filter((c) => c.connectionState === "connected")
        .flatMap((c) => c.getTransceivers())
        .filter((t) => t.currentDirection === "recvonly" && t.receiver.track.kind === "audio")
        .map((t) => t.receiver.jitterBufferTarget),
    );
  }

  /** How much of the sound in the last two seconds was made up, because it was missing, from 0 to 1. */
  async madeUp(): Promise<number> {
    const read = () =>
      this.page.evaluate(async () => {
        let made = 0;
        let all = 0;
        for (const connection of window.connections)
          for (const s of (await connection.getStats()).values())
            if (s.type === "inbound-rtp" && s.kind === "audio") {
              made += s.concealedSamples ?? 0;
              all += s.totalSamplesReceived ?? 0;
            }
        return { made, all };
      });
    const before = await read();
    await this.page.waitForTimeout(2000);
    const after = await read();
    return (after.made - before.made) / (after.all - before.all);
  }

  /** How loud each sound that arrives is on the left and on the right, from 0 to 1. */
  loudness(): Promise<[left: number, right: number][]> {
    return this.page.evaluate(async () => {
      const context = new AudioContext();
      const tracks = window.connections
        .filter((c) => c.connectionState === "connected")
        .flatMap((c) => c.getReceivers().map((r) => r.track))
        .filter((t) => t.kind === "audio" && t.readyState === "live");
      const sounds = tracks.map((track) => {
        const splitter = context.createChannelSplitter(2);
        context.createMediaStreamSource(new MediaStream([track])).connect(splitter);
        return [0, 1].map((side) => {
          const meter = context.createAnalyser();
          splitter.connect(meter, side);
          return meter;
        });
      });
      await new Promise((done) => setTimeout(done, 1000));
      const level = (meter: AnalyserNode) => {
        const samples = new Float32Array(meter.fftSize);
        meter.getFloatTimeDomainData(samples);
        return Math.hypot(...samples) / Math.sqrt(samples.length);
      };
      const levels = sounds.map(([left, right]): [number, number] => [level(left), level(right)]);
      await context.close();
      return levels;
    });
  }

  /** What the sounds that we send are allowed to take, in kbit/s. */
  bitrates(): Promise<number[]> {
    return this.page.evaluate(async () => {
      const found: number[] = [];
      for (const connection of window.connections)
        for (const s of (await connection.getStats()).values())
          if (s.type === "outbound-rtp" && s.kind === "audio" && s.targetBitrate)
            found.push(Math.round(s.targetBitrate / 1000));
      return found.sort((a, b) => a - b);
    });
  }

  /** How wide the pictures are that we send now, of each screen and camera. */
  widths(): Promise<number[]> {
    return this.page.evaluate(async () => {
      const widths: number[] = [];
      for (const connection of window.connections)
        for (const s of (await connection.getStats()).values())
          if (s.type === "outbound-rtp" && s.kind === "video" && s.frameWidth)
            widths.push(s.frameWidth);
      return widths;
    });
  }

  /** How many lost packets of sound this app asked for again. */
  asked(): Promise<number> {
    return this.page.evaluate(async () => {
      let asked = 0;
      for (const connection of window.connections)
        for (const s of (await connection.getStats()).values())
          if (s.type === "inbound-rtp" && s.kind === "audio") asked += s.nackCount ?? 0;
      return asked;
    });
  }

  /** Waits until new pictures keep coming in a video. */
  async sees(video: ReturnType<Page["locator"]>) {
    const frames = () =>
      video.evaluate((v: HTMLVideoElement) => v.getVideoPlaybackQuality().totalVideoFrames);
    await expect(video).toBeVisible();
    const before = await frames();
    await expect.poll(frames).toBeGreaterThan(before + 10);
  }

  /** The ways that sound and video take to the node: "udp" or "tcp". */
  ways(): Promise<string[]> {
    return this.page.evaluate(async () => {
      const ways = new Set<string>();
      for (const connection of window.connections) {
        if (connection.connectionState !== "connected") continue;
        const stats = await connection.getStats();
        for (const s of stats.values())
          if (s.type === "candidate-pair" && s.nominated && s.state === "succeeded")
            ways.add(stats.get(s.remoteCandidateId).protocol);
      }
      return [...ways];
    });
  }

  /** How much still works on sound. After a call that has to be nothing. */
  running(): Promise<number> {
    return this.page.evaluate(() => window.contexts.filter((c) => c.state === "running").length);
  }

  /** The speakers that voices above 100% come from. */
  playsOn(): Promise<string> {
    return this.page.evaluate(async () => {
      const speakers = await navigator.mediaDevices.enumerateDevices();
      const on = window.contexts.filter((c) => c.state === "running");
      const names = on.map((c) => {
        const { sinkId } = c as AudioContext & { sinkId: string };
        return sinkId ? speakers.find((d) => d.deviceId === sinkId)?.label : "System default";
      });
      return names.join();
    });
  }

  /** Whether each microphone that was opened since the start is still on. */
  microphones(): Promise<boolean[]> {
    return this.page.evaluate(() => window.microphones.map((m) => m.readyState === "live"));
  }

  /** Connects and disconnects microphones, so that there are these, the default first. */
  async plug(...names: string[]) {
    await this.page.evaluate((names) => {
      window.plugged = names;
      for (const m of window.microphones) if (!names.includes(m.getSettings().deviceId!)) m.stop();
      navigator.mediaDevices.dispatchEvent(new Event("devicechange"));
    }, names);
  }

  /** The microphones that are on, by name. */
  using(): Promise<string> {
    return this.page.evaluate(() => {
      const on = window.microphones.filter((m) => m.readyState === "live");
      return on.map((m) => m.getSettings().deviceId).join();
    });
  }

  /** What the browser does to the microphones that are on. */
  capturing(what: "noiseSuppression" | "echoCancellation" | "autoGainControl") {
    return this.page.evaluate((what) => {
      const on = window.microphones.filter((m) => m.readyState === "live");
      return on.map((m) => m.getSettings()[what]);
    }, what);
  }

  /** The sounds that the page played since the last time. */
  async heard(): Promise<string[]> {
    await this.page.waitForTimeout(800);
    const tunes = await this.page.evaluate(() => window.tunes.splice(0).map((t) => t.join()));
    return tunes.map((t) => TUNES[t] ?? t);
  }
}

export class World {
  /** Page errors, which no test may have. */
  readonly errors: string[] = [];
  readonly #running = new Set<ChildProcess>();
  readonly #lines: Line[] = [];
  readonly #port: number;
  #ports = 0;
  #node?: ChildProcess;

  constructor(
    readonly browser: Browser,
    readonly dir: string,
    worker: number,
  ) {
    // Below the ports that systems hand out by themselves, so nobody else takes them.
    this.#port = 21_000 + worker * 100;
  }

  get address() {
    return `127.0.0.1:${this.#port}`;
  }

  /** Starts a program that logs to a file of that name. */
  #run(name: string, args: string[], log: string, env = {}) {
    mkdirSync(this.dir, { recursive: true });
    const process_ = spawn(program(name), args, {
      env: { ...process.env, ...env },
      stdio: ["ignore", "ignore", openSync(`${this.dir}/${log}.log`, "a")],
    });
    this.#running.add(process_);
    process_.on("exit", () => this.#running.delete(process_));
    return process_;
  }

  async #answers(url: string) {
    const get = () => fetch(url).then(() => true, () => false); // prettier-ignore
    await expect.poll(get, { intervals: [100] }).toBe(true);
  }

  async startNode() {
    const args = ["-port", `${this.#port}`, "-data", `${this.dir}/node`];
    this.#node = this.#run("sept-node", args, "node");
    await this.#answers(`http://${this.address}/`);
  }

  async stopNode() {
    this.#node!.kill();
    await once(this.#node!, "exit");
  }

  /**
   * Starts an app for someone new. Without `udp`, their network blocks it. With `line`, they
   * have a line to the node that can be bad.
   */
  async person(name: string, options?: Parameters<World["newcomer"]>[1]): Promise<Person> {
    return this.setUp(await this.newcomer(name, options));
  }

  /** Sets Sept up as someone new, without words. */
  async setUp(person: Person) {
    await person.button("Skip").click();
    await person.page.getByPlaceholder("Name").fill(person.name);
    await person.button("Continue").click();
    await person.button("Skip").click(); // the words
    await expect(person.button("Skip")).toBeHidden();
    return person;
  }

  /**
   * The same with the app as people have it, windows and all, for windows.ts. Its page is reached
   * through a port for debugging.
   */
  async real(name: string, more = "") {
    const port = this.#port + ++this.#ports;
    const fake = "--use-fake-ui-for-media-stream --use-fake-device-for-media-stream --mute-audio";
    const about = {
      SEPT_DATA: `${this.dir}/${name}`,
      APPDATA: mkdtempSync(`${tmpdir()}/sept-`), // for what the web view keeps by itself
      SEPT_BROWSER: `--remote-debugging-port=${port} --disable-backgrounding-occluded-windows ${fake} ${more}`,
    };
    const start = () => this.#run("sept-real", [], name, about);
    const app = start();
    await this.#answers(`http://127.0.0.1:${port}/json/version`);
    const [context] = (await chromium.connectOverCDP(`http://127.0.0.1:${port}`)).contexts();
    const page = context.pages()[0] ?? (await context.waitForEvent("page"));
    page.on("pageerror", (e) => this.errors.push(`${name}: ${e.message}`));
    const person = await this.setUp(new Person(name, page));
    /** Starts it once more, which only shows the window of the first. */
    const again = () => once(start(), "exit");
    return { person, process: app.pid!, again };
  }

  /** The same, before they set Sept up. The page can believe that it's on another `system`. */
  async newcomer(name: string, { udp = true, line = false, system = "" } = {}): Promise<Person> {
    const url = `http://127.0.0.1:${this.#port + ++this.#ports}/`;
    this.#run("sept-server", [], name, {
      SEPT_DATA: `${this.dir}/${name}`,
      WAILS_SERVER_HOST: "127.0.0.1",
      WAILS_SERVER_PORT: new URL(url).port,
    });
    await this.#answers(url);
    const userAgent = system && `Mozilla/5.0 (${system}) AppleWebKit/537.36 Chrome/140.0.0.0`;
    const context = await this.browser.newContext(userAgent ? { userAgent } : {});
    const page = await context.newPage();
    page.on("pageerror", (e) => this.errors.push(`${name}: ${e.message}`));
    if (line) this.#lines.push(new Line(this.#port + ++this.#ports, this.#port));
    const own = line ? this.#lines.at(-1) : undefined;
    await page.addInitScript(prepare, { udp, port: own?.port ?? 0 });
    await page.goto(url);
    return new Person(name, page, own);
  }

  /**
   * The window that a chat of someone just got. The app has no windows here, so a second page
   * stands in for it.
   */
  async chatWindow(person: Person): Promise<Person> {
    const place = () =>
      person.page.evaluate(() => {
        const key = Object.keys(localStorage).find((k) => k.startsWith("sept:passed/"));
        return key?.split("/").slice(1);
      });
    await expect.poll(place).toHaveLength(2);
    const [server, channel] = (await place())!;
    const page = await person.page.context().newPage();
    page.on("pageerror", (e) => this.errors.push(`${person.name}'s window: ${e.message}`));
    await page.addInitScript(prepare, { udp: true, port: 0 });
    const url = new URL(person.page.url());
    await page.goto(`${url.origin}/?${new URLSearchParams({ server, channel })}`);
    return new Person(person.name, page);
  }

  /** Adds another device to those of someone who made a server. */
  async device(owner: Person, name: string, options?: Parameters<World["newcomer"]>[1]) {
    const device = await this.newcomer(name, options);
    await owner.button("Settings").first().click();
    await owner.button("Profile").first().click();
    await owner.button("Add a device").click();
    const code = await owner.page.getByText(/^\w{5}-\w{5}\s*@/).textContent();

    await device.button("Skip").click();
    await device.button("I already use Sept").click();
    await device.page.getByRole("textbox", { name: "Code" }).fill(code!.replace(/\s/g, ""));
    await device.page.keyboard.press("Enter");
    // A click in the first moment doesn't count, as it's meant for what was there before.
    await expect(device.page.getByText(`Become ${owner.name}`)).toBeVisible();
    await device.page.waitForTimeout(600);
    await device.page.getByRole("dialog").getByRole("button", { name: "Continue" }).click();
    await expect(
      owner.page.getByRole("heading", { name: /^Add .+ to your devices/ }),
    ).toBeVisible();
    await owner.page.waitForTimeout(600);
    await owner.page.getByRole("dialog").getByRole("button", { name: "Add", exact: true }).click();
    await expect(device.channel("Lounge")).toBeVisible();
    await expect(device.page.getByPlaceholder("Name")).toBeHidden();
    await expect(owner.page.getByRole("dialog")).toBeHidden();
    await owner.button("Close settings").click();
    return device;
  }

  /** Has someone use nothing but our node, as the official one stays out of tests. */
  async settle(person: Person) {
    await person.button("Settings").first().click();
    await person.button("Connection").first().click();
    await person.page.getByRole("textbox", { name: "Address" }).fill(this.address);
    await person.button("Add").click();
    await expect(person.page.getByText(this.address).first()).toBeVisible();
    await person.page.getByText("Only use my nodes").click();
    await person.button("Close settings").click();
  }

  /** Makes a server on the node, with a voice channel called Lounge, and lets the others in. */
  async server(owner: Person, ...others: Person[]) {
    await this.settle(owner);
    await owner.button("Create a server").click();
    await owner.page.getByRole("textbox", { name: "Name" }).fill("Den");
    await owner.button("Create").click();
    const invite = (await owner.page.getByText(/^sept:/).textContent())!.trim();
    await owner.page.keyboard.press("Escape");

    for (const other of others) {
      await other.button("I have an invite").click();
      await other.page.getByRole("textbox", { name: "Invite" }).fill(invite);
      await other.button("Join").click();
      await expect(other.channel("Lounge")).toBeVisible();
    }
  }

  async stop() {
    for (const line of this.#lines) line.close();
    await Promise.all(
      [...this.#running].map((p) => {
        p.kill();
        return once(p, "exit");
      }),
    );
  }
}

export const test = base.extend<{ world: World }>({
  world: async ({ browser }, use, info) => {
    const world = new World(browser, info.outputPath("data"), info.parallelIndex);
    await world.startNode();
    await use(world);
    await Promise.all(browser.contexts().map((c) => c.close()));
    await world.stop();
    expect(world.errors).toEqual([]);
  },
});

export { expect };
