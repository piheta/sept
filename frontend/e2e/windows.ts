// The windows of screens and chats on Windows, with the app as people have it. `hand` moves the real
// pointer and looks at the real screen, and keeps pictures of that in `bin/pictures`.
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { release } from "node:os";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { bin, expect, program, test, type Person } from "./world";

/** A window that someone can see, see hand/main_windows.go. */
type Shown = Record<"handle" | "left" | "top" | "width" | "height", number> & {
  title: string;
  class: string;
  /** And not of WebView2. */
  ours: boolean;
  /** Its size without a title bar and borders. */
  inside: [number, number];
  onTop: boolean;
  inFront: boolean;
};
type Colour = [red: number, green: number, blue: number];

const hand = (...args: (string | number)[]) =>
  JSON.parse(execFileSync(program("sept-hand"), args.map(String), { encoding: "utf8" }));

/** Windows 10 and its servers leave windows square, and the page rounds them. */
const square = Number(release().split(".")[2]) < 22000;

/** That of the screens here, as their width by their height. */
const SHAPE = 16 / 9;

/** What is behind the app is green, and nothing in the app is. */
const isGreen = ([red, green, blue]: Colour) => green > 180 && red < 40 && blue < 40;

/** Keeps a picture of the screen, and returns the colours at these points. */
function picture(name: string, ...points: [x: number, y: number][]): Colour[] {
  mkdirSync(`${bin}/pictures`, { recursive: true });
  return hand("picture", `${bin}/pictures/${name}.png`, ...points.flat());
}

const middle = (w: Shown): [number, number] => [w.left + (w.width >> 1), w.top + (w.height >> 1)];
const box = ({ left, top, width, height }: Shown) => [left, top, width, height];

/** How far the last way of the pointer may be from that of the window: it follows a little late. */
const NEAR = 20;
function near(got: number[], want: number[], what: string) {
  const off = Math.max(...got.map((n, i) => Math.abs(n - want[i])));
  expect.soft(off, `${what}: ${got} instead of ${want}`).toBeLessThanOrEqual(NEAR);
}

test.beforeAll(() => {
  test.setTimeout(900_000);
  // Wails only opens a port for debugging if the app asks for it, and ours never does. So this is
  // the app with one more line, under a name that no build of the app has.
  const root = resolve(import.meta.dirname, "../..");
  const [main, last] = [resolve(root, "main.go"), "PostShutdown: updates.Finish,"];
  const source = readFileSync(main, "utf8");
  expect(source.split(last)).toHaveLength(2);
  const more = `Windows: application.WindowsOptions{AdditionalBrowserArgs: strings.Fields(os.Getenv("SEPT_BROWSER"))},`;
  const [changed, overlay] = [resolve(bin, "main.go.txt"), resolve(bin, "overlay.json")];
  writeFileSync(changed, source.replace(last, `${last}\n\t\t${more}`));
  writeFileSync(overlay, JSON.stringify({ Replace: { [main]: changed } }));
  const how = ["-overlay", overlay, "-tags", "production", "-ldflags", "-H windowsgui"];
  execFileSync("go", ["build", ...how, "-o", program("sept-real"), "."], {
    cwd: root,
    stdio: "inherit",
  });
});

/** Another app that fills the screen, behind everything that opens later. */
let green: ChildProcess;
test.beforeEach(async () => {
  green = spawn(program("sept-hand"), ["green"], { stdio: "inherit" });
  await expect.poll(() => picture("green", [3, 3]).every(isGreen)).toBe(true);
});
test.afterEach(({ world }) => {
  green.kill();
  console.log("the app said:", readFileSync(`${world.dir}/Bob.log`, "utf8"));
});

/** Brings it to the front. The main window leaves the corners of the screen free. */
const useGreen = () => hand("click", 3, 3, 1);

/** Says whether the graphics of this computer are real, as a lot depends on that. */
async function graphics({ page }: Person) {
  const session = await page.context().browser()!.newBrowserCDPSession();
  const { gpu } = await session.send("SystemInfo.getInfo");
  const device = gpu.devices.map((d) => `${d.vendorString} ${d.deviceString}`).join();
  const { glRenderer } = (gpu.auxAttributes ?? {}) as { glRenderer?: string };
  const { gpu_compositing } = (gpu.featureStatus ?? {}) as { gpu_compositing?: string };
  console.log("graphics:", { device, glRenderer, gpu_compositing, system: release() });
}

/** Opens a window and finds it on the screen. */
async function opens({ page }: Person, app: number, click: () => Promise<unknown>) {
  const before = (hand("windows", app) as Shown[]).map((w) => w.handle);
  const opened = page.context().waitForEvent("page");
  await click();
  const there = await opened;
  const fresh = () => (hand("windows", app) as Shown[]).filter((w) => !before.includes(w.handle));
  await expect.poll(() => fresh().length).toBe(1);
  await there.waitForTimeout(1000);
  const [{ handle }] = fresh();
  return {
    page: there,
    /** How it is now. It has to be there. */
    now: () => (hand("windows", app) as Shown[]).find((w) => w.handle === handle)!,
  };
}
type Window = Awaited<ReturnType<typeof opens>>;

/** Nothing is around the page: no title bar, no address, and no window of WebView2. */
async function isBare({ page, now }: Window) {
  const w = now();
  console.log(w);
  expect.soft(w.ours, "a window of ours").toBe(true);
  expect.soft(w.inside[0]).toBe(w.width);
  expect.soft([0, 1], "a pixel more, as Wails has it").toContain(w.inside[1] - w.height);
  const inside = () =>
    page.evaluate(() => [innerWidth, innerHeight].map((n) => n * devicePixelRatio));
  await expect.soft.poll(async () => (await inside()).map(Math.round)).toEqual([w.width, w.height]);
}

/** The window has the shape of its picture, as near as whole pixels get. */
function fits({ now }: Window, shape: number, what: string) {
  const { width, height } = now();
  expect.soft(Math.abs(width / shape - height), `${what}: ${width}x${height}`).toBeLessThan(3);
}

/** Clicks on a button with the real pointer, which also brings its window to the front. */
async function press({ page, now }: Window, name: string) {
  const at = (await page.getByRole("button", { name }).boundingBox())!;
  const { left, top } = now();
  hand("click", Math.round(left + at.x + at.width / 2), Math.round(top + at.y + at.height / 2), 1);
}

/** What is behind a window only shows at its corners. */
function isRound({ now }: Window, name: string, round = square) {
  const w = now();
  const edge = picture(
    name,
    [w.left + 1, w.top + (w.height >> 1)],
    [w.left + (w.width >> 1), w.top + 1],
  );
  const inwards = [...Array(12).keys()];
  const corner = picture(name, ...inwards.map((i): [number, number] => [w.left + i, w.top + i]));
  const others = picture(
    name,
    [w.left + w.width - 2, w.top + 1],
    [w.left + 1, w.top + w.height - 2],
    [w.left + w.width - 2, w.top + w.height - 2],
  );
  console.log(name, "from the corner inwards:", corner.join(" | "), "others:", others.join(" | "));
  expect.soft(edge.some(isGreen), `${name}: sees through its edges`).toBe(false);
  if (round || !square)
    expect.soft(round && [corner[1], ...others].every(isGreen), `${name}: round`).toBe(round);
  else expect.soft([corner[1], ...others].some(isGreen), `${name}: square`).toBe(false);
}

test("screens have windows of their own", async ({ world }) => {
  const ann = await world.person("Ann");
  const { person: bob, process: app } = await world.real("Bob", process.env.SEPT_FLAGS);
  await graphics(bob);
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share();
  await ann.button("Share another screen").click();
  await ann.page.getByRole("menuitem", { name: "Balanced" }).click();
  const inCall = bob.page.locator("[data-tile]").getByLabel("Ann's screen", { exact: true });
  await bob.button("Watch all").click();
  await expect(inCall).toHaveCount(2);
  const open = () => opens(bob, app, () => bob.button("Open in new window").first().click());
  const all = () => hand("windows", app) as Shown[];

  // Two at once, each in its place, without a bar.
  const [first, second] = [await open(), await open()];
  for (const window of [first, second]) {
    await bob.sees(window.page.locator("video"));
    await isBare(window);
    expect.soft(window.now().title).toBe("Ann's screen");
  }
  expect
    .soft(first.now().top, "the second is above the first")
    .toBeGreaterThan(second.now().top + second.now().height);
  expect
    .soft(
      all().filter((w) => !w.ours),
      "nothing of WebView2",
    )
    .toEqual([]);

  // They stay on top of an app that comes to the front, and only their corners show what is there.
  useGreen();
  await bob.page.waitForTimeout(500);
  for (const [i, window] of [first, second].entries()) {
    expect.soft(window.now().onTop).toBe(true);
    expect.soft(isGreen(picture("screens-on-top", middle(window.now()))[0]), "covered").toBe(false);
    isRound(window, `screen-${i + 1}-corners`);
  }

  // The picture moves it.
  let was = first.now();
  const [x, y] = middle(was);
  hand("drag", x, y, x - 300, y - 150);
  near(box(first.now()), [was.left - 300, was.top - 150, was.width, was.height], "moved");

  // Its edges and corners resize it, here out and in by turns. What is across from them stays where it
  // is, and the picture always fills all of it.
  const sides = [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [-1, 1], [1, -1], [-1, -1]]; // prettier-ignore
  for (const [i, [right, down]] of sides.entries()) {
    was = first.now();
    const by = i % 2 ? -40 : 40;
    const hold = (side: number, start: number, size: number) =>
      start + (side > 0 ? size - 3 : side < 0 ? 2 : size >> 2);
    const from = [hold(right, was.left, was.width), hold(down, was.top, was.height)];
    hand("drag", ...from, from[0] + right * by, from[1] + down * by);
    const what = `dragged at ${right}, ${down}`;
    const wanted = [right ? was.width + by : 0, down ? (was.height + by) * SHAPE : 0];
    near([first.now().width], [Math.max(...wanted)], what);
    const stays = (w: Shown) => [
      right < 0 ? w.left + w.width : w.left,
      down < 0 ? w.top + w.height : w.top,
    ];
    expect.soft(stays(first.now()), what).toEqual(stays(was));
    fits(first, SHAPE, what);
  }
  picture("screen-moved-and-resized");
  await isBare(first);

  // The picture gets another shape, and the window goes with it.
  const isTall = ({ now }: Window) => now().height > now().width;
  was = first.now();
  await ann.page.evaluate(() => (window.tall = true));
  await expect.soft.poll(() => isTall(first) && isTall(second)).toBe(true);
  fits(first, 1 / SHAPE, "a tall picture");
  near([...middle(first.now()), first.now().height], [...middle(was), was.width], "tall");
  picture("screen-tall");
  // Such a one is soon higher than the screen. It stops there, and stays where it is.
  const tall = first.now();
  const [edge, half] = [tall.left + tall.width - 3, tall.top + (tall.height >> 1)];
  hand("drag", edge, half, edge + 300, half);
  expect.soft([first.now().left, first.now().top]).toEqual([tall.left, tall.top]);
  fits(first, 1 / SHAPE, "as large as it gets");
  hand("place", tall.handle, ...box(tall));
  await ann.page.evaluate(() => (window.tall = false));
  await expect.soft.poll(() => isTall(first) || isTall(second)).toBe(false);
  near(box(first.now()), box(was), "wide again");

  // Windows or another program gives it some size. It doesn't keep that.
  hand("place", was.handle, 100, 100, 500, 500);
  await first.page.waitForTimeout(1000);
  fits(first, SHAPE, "placed by another program");
  await isBare(first);
  hand("keys", 0x5b, 0x25); // the Windows key and left, for half of the screen
  await first.page.waitForTimeout(1000);
  fits(first, SHAPE, "sent to the left");
  picture("screen-sent-left");
  hand("place", was.handle, ...box(was));
  await expect.soft.poll(() => box(first.now())).toEqual(box(was));

  // A double click is for full screen, where none is on top of another app. Escape ends it.
  was = first.now();
  hand("click", ...middle(was), 2);
  const screen = await bob.page.evaluate(() => [window.screen.width, window.screen.height]);
  await expect.soft.poll(() => box(first.now())).toEqual([0, 0, ...screen]);
  await expect.soft.poll(() => first.now().onTop || second.now().onTop).toBe(false);
  await bob.page.waitForTimeout(1000);
  const [corner, centre] = picture(
    "screen-full",
    [1, screen[1] >> 1],
    [screen[0] >> 1, screen[1] >> 1],
  );
  expect.soft([corner, centre].some(isGreen), "fills the screen").toBe(false);
  await bob.sees(first.page.locator("video"));
  hand("keys", 0x1b);
  await expect.soft.poll(() => box(first.now())).toEqual(box(was));
  await expect.soft.poll(() => first.now().onTop && second.now().onTop).toBe(true);
  await isBare(first);
  useGreen();
  await bob.page.waitForTimeout(500);
  isRound(first, "screen-after-full");

  // Without the pin, other apps cover them. With it they are back at once.
  await press(first, "Keep on top");
  await expect.soft.poll(() => first.now().onTop || second.now().onTop).toBe(false);
  useGreen();
  await bob.page.waitForTimeout(500);
  expect.soft(isGreen(picture("screen-without-pin", middle(first.now()))[0]), "covered").toBe(true);
  await first.page.getByRole("button", { name: "Keep on top" }).click(); // out of reach of the hand
  await expect.soft.poll(() => first.now().onTop && second.now().onTop).toBe(true);
  expect.soft(isGreen(picture("screen-with-pin", middle(first.now()))[0]), "covered").toBe(false);

  // Its X closes one, as a real click. Windows closes the other.
  await press(first, "Close window");
  await expect.soft.poll(() => first.now()).toBeUndefined();
  await expect.soft(inCall).toHaveCount(1);
  hand("close", second.now().handle);
  await expect.soft.poll(() => second.now()).toBeUndefined();
  await expect.soft(inCall).toHaveCount(2);

  // And so does the end of the call.
  const third = await open();
  await bob.sees(third.page.locator("video"));
  await bob.leave();
  await expect.soft.poll(() => third.now()).toBeUndefined();
  expect.soft(all().map((w) => w.title)).toEqual(["Sept"]);
});

test("a chat has a window of its own", async ({ world }) => {
  const ann = await world.person("Ann");
  const { person: bob, process: app } = await world.real("Bob", process.env.SEPT_FLAGS);
  await graphics(bob);
  await world.server(ann, bob);
  const chat = await opens(bob, app, async () => {
    await bob.channel("general").click({ button: "right" });
    await bob.page.getByRole("menuitem", { name: "Open in its own window" }).click();
  });
  await expect(chat.page.getByRole("textbox", { name: "Message general" })).toBeVisible();
  await isBare(chat);
  if (!chat.now().inFront) hand("front", chat.now().handle);

  // Something green has to be behind all of it. So the main window goes out of the way.
  await bob.page.evaluate(() =>
    document.querySelector<HTMLElement>('[aria-label="Minimize"]')!.click(),
  );
  await bob.page.waitForTimeout(1000);
  isRound(chat, "chat-corners");
  expect.soft(isGreen(picture("chat", middle(chat.now()))[0]), "there").toBe(false);

  // Its header moves it, and its edges resize it.
  let was = chat.now();
  hand("drag", was.left + 240, was.top + 30, was.left + 340, was.top + 50);
  near(box(chat.now()), [was.left + 100, was.top + 20, was.width, was.height], "moved");
  was = chat.now();
  const right = was.left + was.width;
  hand("drag", right - 2, was.top + 300, right - 82, was.top + 300);
  near(box(chat.now()), [was.left, was.top, was.width - 80, was.height], "narrower");
  await isBare(chat);
  isRound(chat, "chat-moved-and-resized");

  // A double click makes it as large as the screen, without round corners.
  was = chat.now();
  const header = [was.left + 240, was.top + 30] as const;
  hand("click", ...header, 2);
  await expect.soft.poll(() => chat.now().width).toBeGreaterThan(1000);
  await chat.page.waitForTimeout(1000);
  isRound(chat, "chat-maximised", false);
  hand("click", ...header, 2);
  await expect.soft.poll(() => box(chat.now())).toEqual(box(was));

  await press(chat, "Close window");
  await expect.soft.poll(() => chat.now()).toBeUndefined();
});

test("the main window looks the same, and comes back from the tray", async ({ world }) => {
  const { person: bob, process: app, again } = await world.real("Bob", process.env.SEPT_FLAGS);
  await graphics(bob);
  const main: Window = {
    page: bob.page,
    now: () => (hand("windows", app) as Shown[]).find((w) => w.title === "Sept")!,
  };
  hand("place", main.now().handle, 40, 40, 900, 600); // all of it on a small screen
  await bob.page.waitForTimeout(1000);
  await isBare(main);
  isRound(main, "main-corners");
  await bob.button("Create a server").click();
  await expect(bob.page.getByRole("dialog")).toBeVisible();
  await bob.page.waitForTimeout(500);
  isRound(main, "main-dialog");
  await bob.page.keyboard.press("Escape");

  // A double click on its title bar makes it as large as the screen, without round corners.
  const was = main.now();
  hand("click", was.left + 400, was.top + 16, 2);
  await expect.soft.poll(() => main.now().width).toBeGreaterThan(1000);
  await bob.page.waitForTimeout(1000);
  isRound(main, "main-maximised", false);
  hand("click", was.left + 400, 16, 2);
  await expect.soft.poll(() => box(main.now())).toEqual(box(was));
  await bob.page.waitForTimeout(500);
  isRound(main, "main-after-maximised");

  // Its X only hides it, and starting Sept again brings it back.
  await press(main, "Close window");
  await expect.soft.poll(() => main.now()).toBeUndefined();
  await again();
  await expect.soft.poll(() => main.now()?.inFront).toBe(true);
  await bob.page.waitForTimeout(1000);
  isRound(main, "main-from-the-tray");

  // Its page crashes. The window is there all the time, and round again once the page is back.
  const session = await bob.page.context().newCDPSession(bob.page);
  session.send("Page.crash").catch(() => {});
  for (let i = 0; i < 10; i++) {
    const [there] = picture("main-crashed", middle(main.now()));
    expect.soft(isGreen(there), "there without its page").toBe(false);
  }
  await new Promise((done) => setTimeout(done, 5000));
  isRound(main, "main-back");
});
