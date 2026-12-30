// Makes the film and the pictures in the README: node readme/film.mjs [film|pictures]
// With `frames` it only takes the film's frames, and with `encode` it packs those again, into the file OUT.
//
// It plays the app on invented data (cast.js) in a headless browser, one frame after the
// other, so that a slow computer gives the same film. The shared screens come from
// screens/. Nobody's screen, camera or microphone is used, and no window opens.
//
// Needs ffmpeg, Neovim, and cwebp and webpmux from the webp tools.
//
// The people on camera and the photos are stock footage. ../guide/pictures/README.md says
// where it is from. It isn't in the repository: put the files into footage/ under the names
// below. For whatever is missing, a grey picture of the same size and length takes its place.
//
// site.mjs makes the website's from the same evening.
import { chromium } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { createServer } from "vite";

export const FPS = Number(process.env.FPS) || 15;
const SCALE = 1.344;
/** WebP's quality, for what stays and for what is gone after a moment. */
const SHARP = Number(process.env.SHARP) || 86;
const MOVING = Number(process.env.MOVING) || 62;
export const PORT = Number(process.env.PORT) || 9331;
/** A Thursday evening in January, a week before the LAN at the cabin. */
const TIME = new Date("2027-01-14T20:12:20+01:00");

const here = import.meta.dirname;
const footage = join(here, "footage");
export const temp = join(here, "temp", String(FPS));
export const shots = join(temp, "shots");
const out = join(here, "../../guide/pictures");
const what = process.argv[2] ?? "all";

/** Cameras in the call: how long the clip is, what to cut out of it, and where to begin. */
const cameras = {
  emil: { file: "emil.mp4", seconds: 10, from: 1, crop: "iw*0.6:ih*0.6:iw*0.145:0" },
  lea: { file: "lea.mp4", seconds: 9.3, from: 3.2, crop: "iw*0.4:ih*0.4:iw*0.5:ih*0.13" },
  jonas: { file: "jonas.mp4", seconds: 16, from: 7.4, crop: "iw*0.47:ih*0.47:iw*0.285:0" },
};
const photos = {
  desk: { file: "dunes.jpg", size: "1280x853", to: "1280:853" },
  // Darker and softer, so that the buttons on it are easy to read.
  banner: { file: "code.jpg", size: "1280x853", to: "1280:853", then: "gblur=sigma=5,colorchannelmixer=rr=0.55:gg=0.55:bb=0.65" },
  lan: { file: "lan.jpg", size: "1200x1600", cut: "950:445:195:680", to: "1280:600" },
  // Without the maker's sign above it, and the key with another one.
  keyboard: { file: "keyboard.jpg", size: "1280x577", cut: "640:267:60:215", to: "960:400" },
};
/** Profile pictures: the square to cut out (left, top, size), and what is behind it. */
const faces = {
  tess: { file: "manga.png", cut: [80, 160, 595], behind: "#e8a7c8" },
  mika: { file: "dog.jpg", cut: [189, 0, 228] },
  ravi: { file: "rabbit.jpg", cut: [80, 36, 380] },
  nora: { file: "pixels.png", cut: [34, 0, 576], pixels: true },
  jonas: { file: "helmet.png", cut: [98, 98, 92], behind: "#20333a" },
  sanna: { file: "vampire.png", cut: [50, 0, 150], behind: "#8e2f45" },
  // With sunglasses, from between its eyes.
  ida: { file: "cat.jpg", cut: [160, 6, 170], glasses: [246, 83, 92, -0.03] },
};
/** Who speaks when, in seconds since the call began. Emil and Jonas are heard while their mouths move. */
const voices = [
  ["emil", 0, 1.3], ["ravi", 1.3, 2.2], ["jonas", 2.1, 4.1], ["emil", 3.9, 5.2], ["jonas", 5, 5.8], ["ravi", 6, 7],
  ["emil", 6.8, 8.6], ["mika", 8.8, 10], ["me", 10.2, 11.4],
  ["jonas", 11.8, 13], ["ravi", 13.3, 14.6], ["emil", 14.6, 16.4], ["mika", 16.6, 18],
];
/** How much of each shared screen the film can need. */
const screens = {
  ravi: { page: "flight", from: 11.7, seconds: 20 },
  mika: { page: "sheet", from: 0.4, seconds: 20 },
  emil: { page: "editor", from: 0, seconds: 20 },
};

export const ffmpeg = (...args) =>
  execFileSync("nice", ["-n", "10", "ffmpeg", "-nostdin", "-v", "error", "-y", "-threads", "2", ...args]);
const grey = (size, seed) =>
  ["-f", "lavfi", "-i", `gradients=s=${size}:c0=0x4a5058:c1=0x7b838c:c2=0x5d656e:n=3:seed=${seed}:speed=0.02:r=30`];

export const browser = await chromium.launch({
  args: ["--mute-audio", "--use-angle=metal", "--enable-gpu", "--ignore-gpu-blocklist"],
});

/** Everything that goes into the page, as pictures. What is there already stays. */
async function prepare() {
  mkdirSync(temp, { recursive: true });
  const missing = [];
  Object.entries(cameras).forEach(([name, { file, seconds, from, crop }], i) => {
    const dir = join(temp, `camera-${name}`), path = join(footage, file);
    if (!existsSync(path)) missing.push(file);
    rmSync(dir, { recursive: true, force: true });
    mkdirSync(dir);
    ffmpeg(...(existsSync(path) ? ["-ss", String(from), "-i", path] : grey("1280x720", i + 3)), "-t", String(Math.min(seconds - from, 12)),
      "-vf", `crop=${crop},fps=${FPS},scale=960:540:force_original_aspect_ratio=increase:flags=lanczos,crop=960:540`, "-q:v", "2", join(dir, "%04d.jpg"));
  });
  Object.entries(photos).forEach(([name, { file, size, cut = "iw:ih", to, then = "null" }], i) => {
    const path = join(footage, file);
    if (!existsSync(path)) missing.push(file);
    ffmpeg(...(existsSync(path) ? ["-i", path] : grey(size, i + 20)), "-frames:v", "1", "-vf", `crop=${cut},scale=${to}:force_original_aspect_ratio=increase:flags=lanczos,crop=${to},${then}`, "-q:v", "2", join(temp, `${name}.jpg`));
  });

  const page = await browser.newPage({ viewport: { width: 1280, height: 720 } });
  page.on("pageerror", (e) => console.log("screen:", e.message));
  await page.goto(`file://${join(here, "screens/moon.html")}`);
  await page.locator("canvas").screenshot({ path: join(temp, "face-lea.png") });
  for (const [name, face] of Object.entries(faces)) {
    const path = join(footage, face.file);
    if (!existsSync(path)) missing.push(face.file);
    const url = existsSync(path) && `data:image/${face.file.slice(-3) === "png" ? "png" : "jpeg"};base64,${readFileSync(path, "base64")}`;
    const png = await page.evaluate(cutOut, { ...face, url });
    writeFileSync(join(temp, `face-${name}.png`), png.split(",")[1], "base64");
  }
  writeFileSync(join(temp, "face-icon.png"), (await page.evaluate(drawIcon)).split(",")[1], "base64");
  if (missing.length) console.log("Stand-ins for", [...new Set(missing)].join(", "));

  const shoot = (path) => page.screenshot({ path, type: "jpeg", quality: 94 });
  for (const [name, { page: file, from, seconds }] of Object.entries(screens)) {
    const dir = join(temp, `screen-${name}`);
    if (existsSync(dir)) continue;
    mkdirSync(dir);
    await page.goto(`file://${join(here, "screens", `${file}.html`)}`);
    if (file === "editor") await page.evaluate((code) => window.openFile(...code), code());
    for (let i = 0; i < seconds * FPS; i++) {
      await page.evaluate((t) => window.show(t), from + i / FPS);
      await shoot(join(dir, `${String(i + 1).padStart(4, "0")}.jpg`));
    }
  }
  await page.close();
  ffmpeg("-i", join(temp, "desk.jpg"), "-vf", "gblur=sigma=34", "-q:v", "2", join(temp, "desk-blurred.jpg"));
}

/** Runs in a page. */
async function cutOut({ url, cut, behind = "#6b7280", pixels, glasses }) {
  const canvas = Object.assign(document.createElement("canvas"), { width: 288, height: 288 });
  const g = canvas.getContext("2d");
  g.fillStyle = behind;
  g.fillRect(0, 0, 288, 288);
  if (!url) return canvas.toDataURL();
  const image = Object.assign(new Image(), { src: url });
  await image.decode();
  g.imageSmoothingEnabled = !pixels;
  g.imageSmoothingQuality = "high";
  g.drawImage(image, cut[0], cut[1], cut[2], cut[2], 0, 0, 288, 288);
  if (glasses) {
    const [x, y, wide, tilt] = glasses, drawing = [
      "####################",
      "#.##.#######.##.####",
      "..#.##.####.#.##.##.",
      "..#######..#######..",
      "...#####....#####...",
      "....###......###....",
    ];
    const scale = 288 / cut[2], dot = (wide * scale) / 20;
    g.translate((x - cut[0]) * scale, (y - cut[1]) * scale);
    g.rotate(tilt);
    drawing.forEach((line, row) => [...line].forEach((c, column) => {
      const white = c === "." && row > 0 && row < 3 && line.slice(0, column).includes("#") && line.slice(column).includes("#");
      if (c === "." && !white) return;
      g.fillStyle = white ? "#fff" : "#0b0b0d";
      g.fillRect((column - 10) * dot, (row - 2) * dot, dot + 0.6, dot + 0.6);
    }));
  }
  return canvas.toDataURL();
}

/** Runs in a page. The server's icon: a small plane from above. */
function drawIcon() {
  const canvas = Object.assign(document.createElement("canvas"), { width: 288, height: 288 });
  const g = canvas.getContext("2d");
  const fill = (colour, path) => {
    g.fillStyle = colour;
    g.fill(new Path2D(path));
  };
  const plane = "M0 -118C14 -112 19 -92 19 -72V-40L116 -14Q124 -11 124 -2V12L19 8L11 78L48 94Q52 96 52 102V112L0 106L-52 112V102Q-52 96 -48 94L-11 78L-19 8L-124 12V-2Q-124 -11 -116 -14L-19 -40V-72C-19 -92 -14 -112 0 -118Z";
  fill("#e8613c", "M0 0H288V288H0Z");
  g.rotate(Math.PI / 5);
  g.translate(216, 38);
  fill("#c94a2b", plane);
  g.translate(-14, -8);
  fill("#fff6e6", plane);
  fill("#2c3a52", "M-11 -62Q0 -72 11 -62V-40Q0 -34 -11 -40Z");
  fill("#f2b843", "M124 -2V12L92 11V-20L116 -14Q124 -11 124 -2ZM-124 -2V12L-92 11V-20L-116 -14Q-124 -11 -124 -2Z");
  return canvas.toDataURL();
}

/** The game's own code, in the colours that Neovim gives it. */
export function code() {
  const file = "valley.frag", html = join(temp, "code.html");
  const [, shader] = readFileSync(join(here, "screens/flight.html"), "utf8").match(/<script id="fs"[^>]*>([\s\S]*?)<\/script>/);
  writeFileSync(join(temp, file), shader);
  execFileSync("nvim", ["--clean", "--headless", "-i", "NONE", "-n", join(temp, file), "-c", "packadd nvim.tohtml", "-c", "set termguicolors background=dark", "-c", "colorscheme retrobox",
    "-c", `lua vim.fn.writefile(require('tohtml').tohtml(0, {}), '${html}')`, "-c", "qa!"], { stdio: "ignore" });
  const text = readFileSync(html, "utf8");
  const lines = text.match(/<pre>\n([\s\S]*?)<\/pre>/)[1].split("\n");
  const styles = text.match(/<style>([\s\S]*?)<\/style>/)[1].split("\n").filter((l) => l.startsWith("."));
  return [`game/${file}`, lines, styles.join("\n")];
}

/** Opens the window, and gives what a scene needs to play in it. */
export async function open({ width, height, side, top, bottom, scale = SCALE, corner = 14 }) {
  const context = await browser.newContext({
    viewport: { width, height }, deviceScaleFactor: scale, colorScheme: "dark", locale: "en-GB", timezoneId: "Europe/Oslo",
  });
  const page = await context.newPage();
  page.on("pageerror", (e) => console.log("page:", e.message));
  await page.route("**/stage", (r) => r.fulfill({ path: join(here, "stage.html") }));
  await page.route("**/film/**", (r) => r.fulfill({ path: join(temp, new URL(r.request().url()).pathname.slice(6)) }));
  await page.route("**/src/lib/mock/data.ts*", async (r) => {
    const response = await r.fetch();
    await r.fulfill({ response, body: `${await response.text()}\n${readFileSync(join(here, "cast.js"), "utf8")}` });
  });
  // Photos that came earlier are on the device, and don't have to be fetched as in the invented data.
  await page.route("**/src/lib/mock/backend.ts*", async (r) => {
    const response = await r.fetch();
    await r.fulfill({ response, body: (await response.text()).replace("await wait(60);", "") });
  });
  // How the two sides were divided last time: a call has more room than the chat beside it.
  await context.addInitScript(() => localStorage.setItem("sept:split-ratio", "0.4"));
  await page.clock.install({ time: TIME });
  await page.clock.pauseAt(new Date(TIME.getTime() + 1000));
  await page.goto(`http://127.0.0.1:${PORT}/stage`);
  await page.addStyleTag({ content: `:root { --side: ${side}px; --top: ${top}px; --bottom: ${bottom}px; --corner: ${corner}px }` });
  const app = page.frames()[1];
  await app.waitForFunction(() => window.mockCall);
  const counts = Object.fromEntries(readdirSync(temp).filter((d) => /^(camera|screen)-/.test(d)).map((d) => [d, readdirSync(join(temp, d)).length]));

  await app.evaluate(async () => (window.film = { data: { ...(await import("/src/lib/mock/data.ts")), ...window.mock } }));
  // Streams of our own in place of the drawn ones, which only come when there are none.
  await app.evaluate((counts) => {
    const film = Object.assign(window.film, { shown: {}, async draw(n) {
      const now = window.mockCall.watching.filter((id) => film.shown[id]);
      const seen = [...document.querySelectorAll("video")].filter((v) => now.some((id) => film.shown[id].stream === v.srcObject));
      film.arrived = Promise.all(seen.map((v) => new Promise((r) => v.requestVideoFrameCallback(r))));
      await Promise.all(now.map(async (id) => {
        const { canvas, dir, stream } = film.shown[id];
        // At the end a camera goes backwards, so that nobody freezes.
        const last = counts[dir] - 1, at = dir.startsWith("camera") ? last - Math.abs(last - (n % (2 * last))) : Math.min(n, last);
        const file = `${String(at + 1).padStart(4, "0")}.jpg`;
        const blob = await (await fetch(`/film/${dir}/${file}`)).blob();
        canvas.getContext("2d").drawImage(await createImageBitmap(blob), 0, 0, canvas.width, canvas.height);
        stream.getVideoTracks()[0].requestFrame();
      }));
    } });
    const streams = {};
    for (const dir of Object.keys(counts)) {
      const [kind, name] = dir.split("-");
      const canvas = Object.assign(document.createElement("canvas"), kind === "screen" ? { width: 1280, height: 720 } : { width: 960, height: 540 });
      canvas.getContext("2d").fillRect(0, 0, 1, 1);
      const id = `s-${name}-${kind === "screen" ? "screen0" : "camera"}`;
      film.shown[id] = { canvas, dir, stream: (streams[id] = canvas.captureStream(0)) };
    }
    film.streams = streams;
    // The invented call has everyone speak in turn, also those who only look at their screen.
    const { get, set } = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(window.mockCall), "speaking");
    Object.defineProperty(window.mockCall, "speaking", { get, set() {} });
    film.speak = (who) => set.call(window.mockCall, who);
  }, counts);

  const s = { page, app, context, frames: [], marks: {}, at: 0, x: width * 0.62, y: height * 0.72 };
  /** Puts the pointer there: an arrow, or a hand while the app says that it holds something. */
  const place = async () => {
    const holds = await app.evaluate(() => document.documentElement.style.cursor === "grabbing");
    await page.evaluate(([x, y, holds]) => {
      const pointer = document.getElementById("pointer");
      pointer.style.transform = `translate(${x - 1}px, ${y - 1}px)`;
      pointer.classList.toggle("grabbing", holds);
    }, [s.x, s.y, holds]);
  };
  /** Lets some time pass, without taking a picture. */
  s.step = async (ms = 1000 / FPS) => {
    s.at += ms;
    await page.clock.runFor(Math.round(s.at) - Math.round(s.at - ms));
    for (const frame of [page.mainFrame(), app])
      await frame.evaluate((ms) => {
        for (const a of document.getAnimations()) {
          a.pause();
          const end = a.effect.getComputedTiming().endTime, next = Number(a.currentTime ?? 0) + ms;
          if (next >= end) a.finish();
          else a.currentTime = next;
        }
      }, ms);
    await app.evaluate(([n, voices, fps]) => {
      if (window.mockCall.status === "connected") {
        window.film.from ??= n;
        const at = (n - window.film.from) / fps;
        window.film.speak(Object.fromEntries(voices.filter(([, from, to]) => at >= from && at < to).map(([who]) => [`s-${who}`, true])));
        return window.film.draw(n - window.film.from);
      }
    }, [Math.round((s.at / 1000) * FPS), voices, FPS]);
  };
  s.wait = async (ms) => {
    for (let i = 0; i < Math.round((ms * FPS) / 1000); i++) {
      await s.step();
      if (s.filming) s.frames.push(await s.shoot());
    }
  };
  s.shoot = () => page.screenshot({ omitBackground: true });
  /** Moves the pointer the way a hand does: fast, then slowly at the end. */
  s.glide = async (x, y, ms = 0) => {
    const from = [s.x, s.y], far = Math.hypot(x - s.x, y - s.y);
    const steps = Math.max(2, Math.round(((ms || 220 + far * 0.75) * FPS) / 1000));
    for (let i = 1; i <= steps; i++) {
      const t = i / steps, e = t < 0.5 ? 4 * t ** 3 : 1 - (2 - 2 * t) ** 3 / 2, bend = Math.sin(Math.PI * e) * far * 0.05;
      s.x = from[0] + (x - from[0]) * e + bend;
      s.y = from[1] + (y - from[1]) * e - bend;
      await page.mouse.move(s.x, s.y);
      await place();
      await s.wait(1000 / FPS);
    }
  };
  s.click = async (target, { pause = 180, ...at } = {}) => {
    const box = await target.boundingBox();
    if (!box) throw new Error(`can't see ${target}`);
    await s.glide(box.x + box.width * (at.x ?? 0.5), box.y + box.height * (at.y ?? 0.5));
    await s.wait(pause);
    await page.mouse.down();
    await s.wait(70);
    await page.mouse.up();
  };
  /** Takes something along to another place, and lets go of it there. */
  s.drag = async (target, x, y, ms) => {
    const box = await target.boundingBox();
    await s.glide(box.x + box.width * 0.3, box.y + box.height * 0.5);
    await s.wait(150);
    await page.mouse.down();
    await s.wait(130);
    await s.glide(x, y, ms);
    await s.wait(350);
    await page.mouse.up();
    await place();
  };
  s.type = async (text) => {
    for (const [i, c] of [...text].entries()) {
      await page.keyboard.type(c);
      await s.wait(i % 3 === 2 || c === "," ? 134 : 67);
    }
  };
  await place();
  await s.wait(1500);
  await app.evaluate(() => document.fonts.ready);
  return s;
}

/** Joins the call with everything on. */
export async function joinCall(s) {
  await s.click(s.app.getByRole("button", { name: "Lounge" }).first());
  await s.wait(300);
  await s.app.evaluate(() => (window.mockCall.streams = { ...window.film.streams }));
}

/** Wide enough for the names of two channels side by side. */
export const WINDOW = { width: 1000, height: 667, side: 26, top: 24, bottom: 32 };

/** An evening: a chat, the call with everyone's screens (for so many ms), and the plan for the weekend. */
export async function play(s, look = 1500) {
  const { app, page } = s;
  const nav = app.getByRole("navigation"), chat = nav.getByRole("button", { name: /^general/ });
  await s.click(chat);
  await s.glide(560, 574);
  await s.wait(1500);

  s.filming = true;
  await s.wait(1100);
  await app.evaluate(() => window.mock.emit("typing", { server: "off", channel: "general", key: window.mock.people.mika.key }));
  await s.wait(1000);
  await app.evaluate(() => window.mock.incoming("off", "general", "mika", "ravi has 6 rings and STILL hasn't crashed. come to Lounge"));
  await s.wait(500);
  await s.click(app.getByRole("textbox", { name: /general/ }), { x: 0.3 });
  await s.type("no way, omw");
  await s.wait(200);
  await page.keyboard.press("Enter");
  await s.wait(500);
  await app.evaluate(() => {
    const { messages, people, changed, emit } = window.film.data;
    messages.get("general").at(-1).reactions = [{ emote: "👍", keys: [people.mika.key, people.tess.key] }];
    emit("messages", { server: "off", channel: "general" });
  });
  await s.wait(600);

  s.marks.call = s.frames.length;
  await joinCall(s);
  await s.click(app.getByRole("button", { name: "Watch all" }));
  await s.wait(500);
  // A click beside the tiles gives them all the same size.
  await s.glide(262, 330);
  await page.mouse.down();
  await page.mouse.up();
  s.marks.all = s.frames.length;
  await s.wait(look);
  s.marks.large = s.frames.length;
  await s.click(app.getByRole("button", { name: "Make larger: ravi's screen" }), { x: 0.6 });
  await s.wait(500);

  // Someone asks in the chat, so it comes beside the call.
  await app.evaluate(() => window.mock.incoming("off", "general", "sanna", "is ravi still flying?"));
  await s.wait(400);
  await s.drag(chat, 385, 262, 1000);
  await s.wait(600);
  await s.click(app.getByRole("textbox", { name: /general/ }), { x: 0.4 });
  await s.type("yes, 9 rings now");
  await s.wait(200);
  await page.keyboard.press("Enter");
  await s.wait(1000);
  await s.click(app.getByRole("button", { name: "Close Lounge" }));
  await s.wait(300);

  s.marks.page = s.frames.length;
  await s.click(nav.getByRole("button", { name: "Off by One's page" }));
  await s.wait(900);
  await s.click(app.getByRole("button", { name: "I'm in" }));
  await s.wait(1300);
}

export function keep(frames) {
  rmSync(shots, { recursive: true, force: true });
  mkdirSync(shots);
  frames.forEach((png, i) => writeFileSync(join(shots, `${String(i).padStart(4, "0")}.png`), png));
}

async function film() {
  const s = await open(WINDOW);
  await play(s);
  await s.context.close();
  keep(s.frames);
  if (what !== "frames") encode(join(out, "sept.webp"));
}

const BLOCK = 16;

/**
 * One WebP of all frames. Each has only the blocks that changed. What is gone after a moment
 * doesn't have to be sharp, and what stays gets sharp as soon as it stands still. img2webp
 * can't do that: it keeps old blocks that are only similar, and dark ones show it.
 */
function encode(path) {
  const frames = readdirSync(shots).map((f) => readFileSync(join(shots, f)));
  const dir = join(temp, "frames");
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir);
  const [width, height] = [frames[0].readUInt32BE(16), frames[0].readUInt32BE(20)];
  const columns = Math.ceil(width / BLOCK), rows = Math.ceil(height / BLOCK);
  const pixels = (png) => {
    const path = join(dir, "frame.png");
    writeFileSync(path, png);
    return execFileSync("ffmpeg", ["-nostdin", "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1"], { maxBuffer: 1 << 26 });
  };

  // Which blocks change, and in which frames.
  const kept = [];
  let last;
  frames.forEach((png, i) => {
    if (i && frames[i - 1].equals(png)) return;
    const now = pixels(png), blocks = [];
    for (let block = 0; block < columns * rows; block++) if (!last || differs(last, now, block)) blocks.push(block);
    if (blocks.length) kept.push({ png, at: i, blocks });
    last = now;
  });
  function differs(a, b, block) {
    const left = (block % columns) * BLOCK, top = Math.floor(block / columns) * BLOCK;
    for (let y = top; y < Math.min(height, top + BLOCK); y++)
      for (let i = (y * width + left) * 4, end = (y * width + Math.min(width, left + BLOCK)) * 4; i < end; i++)
        if (Math.abs(a[i] - b[i]) > 1) return true;
    return false;
  }
  /** For each frame and block, when the block changes next. */
  const next = new Array(columns * rows).fill(Infinity);
  for (const frame of kept.toReversed()) {
    frame.stays = next.map((at) => at - frame.at > FPS / 2);
    for (const block of frame.blocks) next[block] = frame.at;
  }

  const rough = new Set(), args = [];
  kept.forEach((frame, n) => {
    const end = kept[n + 1]?.at ?? frames.length;
    const settled = [...new Set([...frame.blocks, ...rough])].filter((b) => frame.stays[b]);
    const isSharp = n === 0 || settled.length > 60 || (settled.length && end - frame.at > 2);
    const blocks = isSharp ? new Set([...frame.blocks, ...settled]) : new Set(frame.blocks);
    for (const b of blocks) isSharp && frame.stays[b] ? rough.delete(b) : rough.add(b);

    const xs = [...blocks].map((b) => b % columns), ys = [...blocks].map((b) => Math.floor(b / columns));
    const left = Math.min(...xs) * BLOCK, top = Math.min(...ys) * BLOCK;
    const w = Math.min(width, (Math.max(...xs) + 1) * BLOCK) - left, h = Math.min(height, (Math.max(...ys) + 1) * BLOCK) - top;
    const from = pixels(frame.png), part = Buffer.alloc(w * h * 4);
    // What is left out is transparent, but keeps its colours beside what isn't: WebP smooths
    // the edges of blocks, and would mix in whatever is there. Further away, one colour will do.
    for (let y = 0; y < h; y += BLOCK)
      for (let x = 0; x < w; x += BLOCK) {
        const block = ((y + top) / BLOCK) * columns + (x + left) / BLOCK;
        const near = [-1, 0, 1].some((dy) => [-1, 0, 1].some((dx) => blocks.has(block + dy * columns + dx)));
        const middle = ((y + top + BLOCK / 2) * width + x + left + BLOCK / 2) * 4;
        for (let line = y; line < Math.min(h, y + BLOCK); line++)
          for (let column = x; column < Math.min(w, x + BLOCK); column++) {
            const start = near ? ((line + top) * width + column + left) * 4 : middle, to = (line * w + column) * 4;
            from.copy(part, to, start, start + 4);
            if (!blocks.has(block)) part[to + 3] = 0;
          }
      }
    const name = join(dir, String(n).padStart(4, "0"));
    writeFileSync(`${name}.pam`, Buffer.concat([Buffer.from(`P7\nWIDTH ${w}\nHEIGHT ${h}\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n`), part]));
    execFileSync("nice", ["-n", "10", "cwebp", "-quiet", "-q", String(isSharp ? SHARP : MOVING), "-m", "6", "-exact", "-sharp_yuv", `${name}.pam`, "-o", `${name}.webp`]);
    rmSync(`${name}.pam`);
    const time = (at) => Math.round((at * 1000) / FPS);
    args.push("-frame", `${name}.webp`, `+${time(end) - time(frame.at)}+${left}+${top}+0+b`);
  });
  execFileSync("webpmux", [...args, "-loop", "0", "-o", path]);
  console.log(`${path}: ${(frames.length / FPS).toFixed(1)} s, ${kept.length} frames, ${(statSync(path).size / 1e6).toFixed(2)} MB`);
}

/** The still pictures. */
async function pictures() {
  const save = async (s, name) => {
    const png = join(temp, `${name}.png`);
    writeFileSync(png, await s.shoot());
    execFileSync("cwebp", ["-quiet", "-q", "84", "-m", "6", "-sharp_yuv", png, "-o", join(out, `${name}.webp`)]);
    console.log(`${name}.webp: ${(statSync(join(out, `${name}.webp`)).size / 1e3).toFixed(0)} KB`);
  };
  // In place of the film, for people who asked their system for less motion.
  let s = await open(WINDOW);
  await joinCall(s);
  await s.click(s.app.getByRole("button", { name: "Watch all" }));
  await s.wait(700);
  await s.glide(262, 330);
  await s.page.mouse.down();
  await s.page.mouse.up();
  await s.glide(262, 610);
  await s.wait(1400);
  await save(s, "call");
  await s.context.close();

  const small = { width: 700, height: 540, side: 20, top: 18, bottom: 26, scale: 2, corner: 12 };
  s = await open(small);
  await s.click(s.app.getByRole("button", { name: "People" }).first());
  await s.wait(300);
  await s.click(s.app.getByRole("navigation").getByRole("button", { name: /tess/ }).first());
  await s.glide(420, 505);
  await s.wait(1200);
  await save(s, "chat");
  await s.context.close();

  s = await open(small);
  await s.app.evaluate(() => {
    const { state, changed } = window.film.data, [call] = state.servers[0].calls;
    call.participants = call.participants.filter((p) => p.shares.some((share) => share.kind === "camera"));
    for (const p of call.participants) p.shares = p.shares.filter((share) => share.kind !== "screen");
    changed();
  });
  await joinCall(s);
  await s.glide(420, 505);
  // Until nora speaks.
  await s.wait(3400);
  await save(s, "cameras");
  await s.context.close();
}

/** Does it with the app's page running, and everything prepared. */
export async function run(work) {
  const server = await createServer({ root: join(here, ".."), logLevel: "error", server: { port: PORT, strictPort: true, host: "127.0.0.1", hmr: false, watch: null } });
  await server.listen();
  try {
    await prepare();
    await work();
  } finally {
    await browser.close();
    await server.close();
  }
}

if (import.meta.main)
  await run(async () => {
    mkdirSync(out, { recursive: true });
    if (what === "encode") encode(process.env.OUT);
    else if (what !== "pictures") await film();
    if (what === "all" || what === "pictures") await pictures();
  });
