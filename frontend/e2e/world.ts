// Real apps, built without a window, on a real node. Each person has an app of their
// own, and a page in a headless browser that is used the way a person would.
import { test as base, expect, type Browser, type Page } from "@playwright/test";
import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { mkdirSync, openSync } from "node:fs";
import { resolve } from "node:path";

const bin = process.env.SEPT_BIN ?? resolve(import.meta.dirname, "../../bin");

const program = (name: string) => `${bin}/${name}${process.platform === "win32" ? ".exe" : ""}`;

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
    tunes: number[][];
  }
}

/** Runs in the page before anything else does. */
function prepare({ udp }: { udp: boolean }) {
  // Headless browsers have no screen to share, so there's a moving picture instead.
  navigator.mediaDevices.getDisplayMedia = async () => {
    const canvas = Object.assign(document.createElement("canvas"), { width: 1280, height: 720 });
    const g = canvas.getContext("2d")!;
    let x = 0;
    setInterval(() => {
      g.fillStyle = "#224";
      g.fillRect(0, 0, 1280, 720);
      g.fillStyle = "#fff";
      g.fillRect((x += 9) % 1280, 240, 160, 240);
    }, 50);
    return canvas.captureStream(20);
  };

  // Real microphones and cameras take a moment to open, and a lot can happen in it.
  const open = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
  navigator.mediaDevices.getUserMedia = async (wanted) => {
    await new Promise((done) => setTimeout(done, 500));
    return open(wanted);
  };

  window.connections = [];
  window.RTCPeerConnection = class extends RTCPeerConnection {
    constructor(config?: RTCConfiguration) {
      super(config);
      window.connections.push(this);
    }
    override setRemoteDescription(to: RTCSessionDescriptionInit) {
      if (udp) return super.setRemoteDescription(to);
      // Without the node's UDP addresses, only TCP is left.
      const lines = to.sdp!.split("\r\n").filter((l) => !/^a=candidate:\S+ \d udp /i.test(l));
      return super.setRemoteDescription({ type: to.type, sdp: lines.join("\r\n") });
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

export class Person {
  constructor(
    readonly name: string,
    readonly page: Page,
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

  async newVoiceChannel(name: string) {
    await this.button("New channel").click();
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

  async share() {
    await this.button("Share your screen").click();
    await this.page.getByRole("menuitem", { name: "Balanced" }).click();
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

  /** Starts an app for someone new. Without `udp`, their network blocks it. */
  async person(name: string, { udp = true } = {}): Promise<Person> {
    const url = `http://127.0.0.1:${this.#port + ++this.#ports}/`;
    this.#run("sept-server", [], name, {
      SEPT_DATA: `${this.dir}/${name}`,
      WAILS_SERVER_HOST: "127.0.0.1",
      WAILS_SERVER_PORT: new URL(url).port,
    });
    await this.#answers(url);
    const page = await (await this.browser.newContext()).newPage();
    page.on("pageerror", (e) => this.errors.push(`${name}: ${e.message}`));
    await page.addInitScript(prepare, { udp });
    await page.goto(url);
    await page.getByPlaceholder("Name").fill(name);
    await page.getByRole("button", { name: "Continue" }).click();
    return new Person(name, page);
  }

  /** Makes a server on the node, with a voice channel called Lounge, and lets the others in. */
  async server(owner: Person, ...others: Person[]) {
    await owner.button("Settings").first().click();
    await owner.button("Connection").first().click();
    await owner.page.getByRole("textbox", { name: "Address" }).fill(this.address);
    await owner.button("Add").click();
    await expect(owner.page.getByText(this.address).first()).toBeVisible();
    await owner.button("Close settings").click();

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
