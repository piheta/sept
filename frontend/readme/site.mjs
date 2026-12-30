// Makes the films and the pictures on the website: node readme/site.mjs [film|small|pictures|preview]
//
// They show the same evening as the README's, which film.mjs has, and need the same tools
// and footage. Here only the window is in them, and behind it is the sky of the page.
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";

// Videos can be smoother than the README's film, and stay small.
process.env.FPS ??= "30";
const { FPS, PORT, WINDOW, browser, code, ffmpeg, joinCall, open, play, run, temp } = await import("./film.mjs");

const here = import.meta.dirname, docs = join(here, "../../docs");
const what = process.argv[2] ?? "all";
/** For phones: narrow, so that the text in it can be read there. */
const SMALL = { width: 540, height: 660, side: 0, top: 0, bottom: 0, scale: 1.5 };

const size = (path) => `${path}: ${(statSync(path).size / 1e3).toFixed(0)} KB`;
const webp = (png, name, quality = 82) => {
  const path = join(docs, `${name}.webp`);
  execFileSync("cwebp", ["-quiet", "-q", String(quality), "-m", "6", "-sharp_yuv", png, "-o", path]);
  console.log(size(path));
};

/** Takes the page's sky, where the window hides it, to shine through the window. */
async function sky() {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
  await page.route("https://**", (r) => r.abort());
  await page.goto(`file://${join(docs, "index.html")}`);
  await page.addStyleTag({ content: "nav, .hero > *, .frame, .chapters { opacity: 0 !important }" });
  await page.locator(".frame").screenshot({ path: join(temp, "sky.png") });
  await page.close();
  const behind = join(temp, "desk-blurred.jpg");
  ffmpeg("-i", join(temp, "sky.png"), "-vf", "scale=iw/2:-1,gblur=sigma=34,eq=saturation=1.5:brightness=0.03", "-q:v", "2", behind);
  copyFileSync(behind, join(temp, "desk.jpg"));
}

/** Leaves out the desk around the window, and keeps the pictures on the disk: there are many. */
function onlyWindow(s, { width, height, side, top, bottom }, name) {
  const dir = join(temp, name);
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir);
  let n = 0;
  s.shoot = async () => {
    const path = join(dir, `${String(n++).padStart(4, "0")}.png`);
    await s.page.screenshot({ path, clip: { x: side, y: top, width: width - 2 * side, height: height - top - bottom } });
    return path;
  };
}

/** Packs the film, so that it begins with the frame `first` and goes round. */
function pack(s, first, name, crf) {
  const frames = [...s.frames.slice(first), ...s.frames.slice(0, first)];
  const list = join(temp, `${name}.txt`), path = join(docs, `${name}.mp4`);
  writeFileSync(list, frames.map((f) => `file '${f}'\nduration ${1 / FPS}\n`).join(""));
  ffmpeg("-f", "concat", "-safe", "0", "-r", String(FPS), "-i", list, "-frames:v", String(frames.length),
    "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2:out_color_matrix=bt709:out_range=tv,format=yuv420p",
    "-c:v", "libx264", "-preset", "veryslow", "-crf", String(crf), "-profile:v", "high", "-refs", "4", "-g", String(FPS * 4),
    // Without a word on the colours, Safari shows the film lighter than the picture before it.
    "-bsf:v", "h264_metadata=colour_primaries=1:transfer_characteristics=13:matrix_coefficients=1", "-movflags", "+faststart", "-an", path);
  const at = Object.entries(s.marks).map(([mark, n]) => `${mark} ${(((n - first + frames.length) % frames.length) / FPS).toFixed(2)}`);
  console.log(`${size(path)}, ${(frames.length / FPS).toFixed(1)} s, ${at.join(", ")}`);
  webp(frames[0], name);
}

async function film() {
  const s = await open({ ...WINDOW, scale: 2 });
  onlyWindow(s, WINDOW, "film");
  await play(s, 3200);
  // Back to where it began, so that nobody sees where the film goes round.
  s.marks.chat = s.frames.length;
  await s.click(s.app.getByRole("navigation").getByRole("button", { name: /^general/ }));
  await s.context.close();
  pack(s, s.marks.all + FPS / 3, "film", 27);
}

/** The same evening for phones. There's no room for two things side by side. */
async function small() {
  const s = await open(SMALL);
  onlyWindow(s, SMALL, "film-small");
  const { app } = s, nav = app.getByRole("navigation"), chat = nav.getByRole("button", { name: /^general/ });
  await s.click(chat);
  await s.glide(330, 590);
  await s.wait(1500);

  s.filming = true;
  s.marks.chat = 0;
  await s.wait(700);
  await app.evaluate(() => window.mock.emit("typing", { server: "off", channel: "general", key: window.mock.people.mika.key }));
  await s.wait(900);
  await app.evaluate(() => window.mock.incoming("off", "general", "mika", "ravi has 6 rings and STILL hasn't crashed. come to Lounge"));
  await s.wait(1700);
  s.marks.call = s.frames.length;
  await joinCall(s);
  await s.click(app.getByRole("button", { name: "Watch all" }));
  await s.glide(480, 632);
  s.marks.all = s.frames.length;
  await s.wait(3400);
  s.marks.large = s.frames.length;
  await s.click(app.getByRole("button", { name: "Make larger: ravi's screen" }), { x: 0.6 });
  await s.wait(3200);
  // Otherwise the call would cover the name of the server.
  await s.click(app.getByRole("button", { name: "Leave call" }));
  await s.wait(300);
  s.marks.page = s.frames.length;
  await s.click(nav.getByRole("button", { name: "Off by One's page" }));
  await s.wait(1100);
  await s.click(app.getByRole("button", { name: "I'm in" }));
  await s.wait(1300);
  await s.click(chat);
  await s.context.close();
  pack(s, s.marks.all + FPS / 3, "film-small", 26);
}

async function save(page, name) {
  const png = join(temp, `${name}.png`);
  await page.screenshot({ path: png });
  webp(png, name);
}

/** The still pictures. */
async function pictures() {
  const small = { width: 480, height: 430, side: 0, top: 0, bottom: 0, scale: 2 };

  let s = await open(small);
  await s.click(s.app.getByRole("button", { name: "People" }).first());
  await s.wait(300);
  await s.click(s.app.getByRole("navigation").getByRole("button", { name: /tess/ }).first());
  await s.glide(400, 412);
  await s.wait(1200);
  await save(s.page, "private");
  await s.context.close();

  s = await open(small);
  await s.click(s.app.getByRole("button", { name: "Settings" }).first());
  await s.wait(300);
  const add = s.app.getByRole("button", { name: "Add a device" });
  await add.scrollIntoViewIfNeeded();
  await s.click(add);
  await s.glide(352, 392);
  await s.wait(1200);
  await save(s.page, "devices");
  await s.context.close();

  s = await open(small);
  await s.click(s.app.getByRole("button", { name: "Off by One options" }));
  await s.wait(300);
  await s.click(s.app.getByRole("menuitem", { name: /Roles/ }));
  await s.wait(300);
  await s.click(s.app.getByRole("dialog").getByRole("button", { name: /Devs/ }));
  await s.wait(600);
  await s.glide(296, 366);
  await s.wait(800);
  await save(s.page, "roles");
  await s.context.close();

  await desk();
}

/** Someone works on the game's code, with ravi's screen in a window of its own. */
async function desk() {
  const s = await open({ ...SMALL, scale: 2 });
  await joinCall(s);
  await s.click(s.app.getByRole("button", { name: "Watch all" }));
  await s.wait(800);
  await s.app.getByRole("button", { name: "Make larger: ravi's screen" }).hover();
  const [popout] = await Promise.all([
    s.context.waitForEvent("page"),
    s.app.getByRole("button", { name: "Open in new window" }).first().click(),
  ]);
  await popout.setViewportSize({ width: 560, height: 315 });
  await s.wait(700);
  await popout.locator("p[role=status]").waitFor({ state: "detached" });
  await popout.screenshot({ path: join(temp, "popout.png") });
  await s.context.close();

  copyFileSync(join(here, "../../build/appicon.png"), join(temp, "appicon.png"));
  copyFileSync(join(here, "screens/editor.html"), join(temp, "editor.html"));
  for (const [name, viewport] of [["desk", { width: 1200, height: 680 }], ["desk-small", { width: 540, height: 460 }]]) {
    const page = await browser.newPage({ viewport, deviceScaleFactor: name === "desk" ? 1.6 : 2 });
    await page.route("**/desk", (r) => r.fulfill({ path: join(here, "desk.html") }));
    await page.route("**/film/**", (r) => r.fulfill({ path: join(temp, new URL(r.request().url()).pathname.slice(6)) }));
    await page.goto(`http://127.0.0.1:${PORT}/desk`);
    const editor = page.frames()[1];
    await editor.evaluate((code) => (window.openFile(...code), window.show(9.5)), code());
    await page.evaluate(() => Promise.all([...document.images].map((image) => image.decode())));
    await save(page, name);
    await page.close();
  }
}

/** What others see when someone shares the link. */
async function preview() {
  const s = await open({ width: 960, height: 504, side: 0, top: 0, bottom: 0, scale: 1.25 });
  await joinCall(s);
  await s.click(s.app.getByRole("button", { name: "Watch all" }));
  await s.wait(700);
  await s.glide(236, 260);
  await s.page.mouse.down();
  await s.page.mouse.up();
  await s.glide(236, 440);
  await s.wait(1400);
  const png = join(temp, "preview.png"), path = join(docs, "preview.jpg");
  await s.page.screenshot({ path: png });
  await s.context.close();
  ffmpeg("-i", png, "-q:v", "3", path);
  console.log(size(path));
}

await run(async () => {
  await sky();
  for (const [name, make] of Object.entries({ film, small, pictures, preview })) if (what === "all" || what === name) await make();
});
