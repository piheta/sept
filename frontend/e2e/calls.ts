import { covers, expect, methodOf, test, type Person, type World } from "./world";

test("everyone hears everyone, but nobody who is muted", async ({ world }) => {
  const [ann, bob, cat] = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Cat"),
  ];
  await world.server(ann, bob, cat);
  for (const person of [ann, bob, cat]) await person.join();
  for (const person of [ann, bob, cat]) await expect.poll(() => person.hearing()).toBe(2);
  expect(await ann.ways()).toEqual(["udp"]);

  await bob.button("Mute").click();
  await expect(ann.tile("Bob")).toHaveAccessibleName("Bob, muted");
  await expect.poll(() => ann.hearing()).toBe(1);
  await expect.poll(() => bob.hearing()).toBe(2);
});

test("someone who is deafened gets no sound until the others see that it's over", async ({
  world,
}) => {
  const [ann, bob, cat] = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Cat"),
  ];
  await world.server(ann, bob, cat);
  await ann.join();
  await bob.join();
  await ann.share({ sound: true });
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);
  await expect.poll(() => bob.hearing()).toBe(2);
  const stores = await bob.stores();

  await bob.button("Deafen").click();
  await expect(ann.tile("Bob")).toHaveAccessibleName("Bob, deafened");
  await bob.page.waitForTimeout(500); // for what was on its way
  expect(await bob.packets()).toBe(0);
  await bob.sees(screen);

  // Cat's voice is new to Bob, and he misses nothing of it either.
  await cat.join();
  await expect.poll(() => ann.hearing()).toBe(1);
  await expect.poll(() => cat.hearing()).toBe(1);
  expect(await bob.packets()).toBe(0);
  // That nothing came is no reason to play anyone later from now on.
  await expect.poll(() => bob.stores()).toEqual([...stores, 0]);
  const asked = await bob.asked();
  await bob.button("Undeafen").click();
  await expect(ann.tile("Bob")).toHaveAccessibleName("Bob");
  await expect.poll(() => bob.hearing()).toBe(3);
  expect((await bob.stores())[2]).toBe(0);
  expect(await bob.madeUp()).toBeLessThan(0.02);
  expect(await bob.asked()).toBe(asked);
});

test("a voice plays although the browser tidies up as it begins", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  // Chromium does so by itself every few seconds. That can hit the moment before a voice is set up.
  const [worker] = ann.page.workers();
  await worker.evaluate(() => {
    const { gc } = self as unknown as { gc(how: object): void };
    self.addEventListener("rtctransform", () =>
      setTimeout(() => gc({ type: "major", execution: "async" })),
    );
  });
  await bob.join();
  await expect.poll(() => ann.hearing()).toBe(1);
});

test("a screen can be watched, stopped and shared again", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  for (let i = 0; i < 2; i++) {
    await ann.share();
    await bob.button("Watch: Ann's screen").click();
    await bob.sees(screen);
    await ann.stopSharing();
    await expect(screen).toBeHidden();
  }
});

test("an old picture of a screen shows blurred until it's watched", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await ann.share();
  await bob.join();
  const old = bob.page.locator("[data-tile] img[src^='data:image/jpeg']");
  await expect(old).toHaveCSS("filter", /blur/, { timeout: 15_000 }); // Ann's app makes it first
  await bob.button("Watch: Ann's screen").click();
  await bob.sees(bob.page.getByLabel("Ann's screen", { exact: true }));
  await expect(old).toHaveCount(0);
  await bob.button("Stop watching").click();
  await expect(old).toBeVisible();
});

test("a screen shows while the pointer rests on it, and a click keeps it", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share();
  const watch = bob.button("Watch: Ann's screen");
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  const videos = bob.page.locator("[data-tile] video");
  const away = () => bob.page.mouse.move(640, 3);
  await expect(watch).toBeVisible();

  await watch.hover();
  await bob.sees(screen);
  await expect(watch).toBeVisible();
  await away();
  await expect(videos).toHaveCount(0);

  await watch.hover();
  await bob.sees(screen);
  await watch.click();
  await expect(watch).toBeHidden();
  await away();
  await bob.sees(screen);

  // The pointer is still there after "Stop watching", but that was meant.
  await bob.button("Stop watching").click();
  await bob.page.waitForTimeout(1000);
  await expect(videos).toHaveCount(0);

  // It doesn't go on without its tile, which can go while the pointer is on it.
  await away();
  await watch.hover();
  await bob.sees(screen);
  await bob.page.keyboard.press("Alt+ArrowDown");
  await expect(videos).toHaveCount(0);
  await away();
  await bob.channel("Lounge").click();
  await expect(watch).toBeVisible();
  await expect(videos).toHaveCount(0);
});

/** Bob watches this many screens of Ann's. */
async function watching(world: World, count = 1, system = "") {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob", { system })];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share();
  for (let i = 1; i < count; i++) {
    await ann.button("Share another screen").click();
    await ann.page.getByRole("menuitem", { name: "Balanced" }).click();
  }
  /** Those that the call shows itself. */
  const inCall = bob.page.locator("[data-tile]").getByLabel("Ann's screen", { exact: true });
  await bob.button(count > 1 ? "Watch all" : "Watch: Ann's screen").click();
  await expect(inCall).toHaveCount(count);
  return { ann, bob, inCall };
}

/** Moves the first screen that someone watches to its own window. */
async function popOut(person: Person) {
  const opened = person.page.waitForEvent("popup");
  await person.button("Open in new window").first().click();
  return opened;
}

/** What the page asks the app to do with such windows, by the name of a method of Desktop. */
async function askedOf(person: Person, method: string) {
  const [id, asked] = [methodOf(method), [] as unknown[]];
  await person.page.route("**/wails/runtime", (route) => {
    const { args } = route.request().postDataJSON() as {
      args?: { methodID?: number; args: unknown[] };
    };
    if (args?.methodID === id) asked.push(args.args[0]);
    return route.fallback();
  });
  return asked;
}

test.describe("a screen in its own window", () => {
  test("shows the picture there, and no longer in the call", async ({ world }) => {
    const { bob, inCall } = await watching(world);
    const window = await popOut(bob);
    await bob.sees(window.getByLabel("Ann's screen", { exact: true }));
    await expect(window).toHaveTitle("Ann's screen");
    await expect(window.getByRole("main")).toHaveCSS("position", "fixed"); // it has our styles
    await expect(inCall).toHaveCount(0);
  });

  test("leaves room for another", async ({ world }) => {
    const { bob } = await watching(world, 2);
    const windows = [await popOut(bob), await popOut(bob)];
    for (const window of windows) await bob.sees(window.locator("video"));
  });

  test("is moved and resized by what it shows on Windows", async ({ world }) => {
    const { bob } = await watching(world, 1, "Windows NT 10.0");
    const window = await popOut(bob);
    await bob.sees(window.locator("video"));
    // Nothing moves here, so this is about what the page tells the app.
    const asked = await askedOf(bob, "MovePopout");
    const { mouse } = window;
    const pull = async (x: number, y: number) => {
      await mouse.move(x, y);
      await mouse.down();
      for (let i = 1; i < 9; i++) await mouse.move(x - i, y - i);
      await mouse.up();
    };
    await pull(200, 100);
    await expect.poll(() => asked).toEqual([""]);
    await pull(478, 268);
    await pull(478, 130);
    await expect.poll(() => asked).toEqual(["", "se", "e"]);

    // A double click is still for full screen, where nothing moves. Nor do the buttons move it.
    const pin = (await window.getByRole("button", { name: "Keep on top" }).boundingBox())!;
    await pull(pin.x + 20, pin.y + 20);
    await mouse.dblclick(200, 100);
    await expect.poll(() => window.evaluate(() => !!document.fullscreenElement)).toBe(true);
    await pull(200, 100);
    await pull(1, 100);
    expect(asked).toEqual(["", "se", "e"]);
  });

  test("takes on the shape of its picture on Windows", async ({ world }) => {
    const { ann, bob } = await watching(world, 1, "Windows NT 10.0");
    const asked = await askedOf(bob, "ShapePopouts");
    const video = (await popOut(bob)).locator("video");
    await bob.sees(video);
    const before = asked.length;
    await ann.page.evaluate(() => (window.tall = true));
    await expect.poll(() => asked.length).toBeGreaterThan(before);
    const isTall = (v: HTMLVideoElement) => v.videoWidth < v.videoHeight;
    expect(await video.evaluate(isTall)).toBe(true);
  });

  test("doesn't open what is dropped on it", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    const refused = await window.locator("video").evaluate((v) =>
      ["dragover", "drop"].map((type) => {
        return !v.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true }));
      }),
    );
    expect(refused).toEqual([true, true]);
  });

  test("closes as usual when another one shows something else on Windows", async ({ world }) => {
    const { bob } = await watching(world, 2, "Windows NT 10.0");
    const [lost, window] = [await popOut(bob), await popOut(bob)];
    await lost.route("http://elsewhere.test/", (route) => route.fulfill({ body: "elsewhere" }));
    await lost.evaluate(() => void (location.href = "http://elsewhere.test/"));
    await expect(lost.getByText("elsewhere")).toBeVisible();
    await window.getByRole("button", { name: "Stop watching" }).click();
    await expect.poll(() => window.isClosed()).toBe(true);
    await bob.leave();
    await expect.poll(() => lost.isClosed()).toBe(true);
  });

  test("has round corners on Windows, with nothing around them", async ({ world }) => {
    const { bob } = await watching(world, 1, "Windows NT 10.0");
    const window = await popOut(bob);
    await bob.sees(window.locator("video"));
    expect(await covers(window)).toEqual([0, 255]);
  });

  test("is filled again when it loads again on Windows", async ({ world }) => {
    const { bob } = await watching(world, 1, "Windows NT 10.0");
    const window = await popOut(bob);
    await bob.sees(window.locator("video"));
    await window.evaluate(() => location.reload());
    await expect(window.getByRole("button", { name: "Close window" })).toHaveCount(1);
    await bob.sees(window.locator("video"));
    await window.getByRole("button", { name: "Close window" }).click();
    await expect.poll(() => window.isClosed()).toBe(true);
  });

  test("goes back to the call when its window is closed", async ({ world }) => {
    const { bob, inCall } = await watching(world);
    const window = await popOut(bob);
    await window.getByRole("button", { name: "Close window" }).click();
    await bob.sees(inCall);
  });

  test("goes back to the call when its window is reloaded", async ({ world }) => {
    const { bob, inCall } = await watching(world);
    const window = await popOut(bob);
    await bob.sees(window.locator("video"));
    await window.reload().catch(() => {}); // it can close before that is done
    await bob.sees(inCall);
    expect(window.isClosed()).toBe(true);
  });

  test("can be brought back from the call", async ({ world }) => {
    const { bob, inCall } = await watching(world);
    const window = await popOut(bob);
    await bob.button("Bring back: Ann's screen").click();
    await bob.sees(inCall);
    expect(window.isClosed()).toBe(true);
  });

  test("is small and on top at first, and remembers if it shouldn't be", async ({ world }) => {
    const { bob } = await watching(world);
    const first = await popOut(bob);
    const pin = { name: "Keep on top" };
    expect(first.viewportSize()!.width).toBe(480);
    await expect(first.getByRole("button", { ...pin, pressed: true })).toHaveCount(1);
    await first.getByRole("button", pin).click();
    await expect(first.getByRole("button", { ...pin, pressed: false })).toHaveCount(1);
    await first.getByRole("button", { name: "Close window" }).click();

    const second = await popOut(bob);
    expect(second.viewportSize()!.width).toBe(960);
    await expect(second.getByRole("button", { ...pin, pressed: false })).toHaveCount(1);
  });

  test("asks to be on top of other apps, but not while one fills the screen", async ({ world }) => {
    const { bob } = await watching(world);
    // Nothing here can be on top, so this is about what the page tells the app.
    const asked = await askedOf(bob, "KeepOnTop");
    const window = await popOut(bob);
    await expect.poll(() => asked).toEqual([true]); // as at the start
    await window.getByRole("button", { name: "Full screen" }).click();
    await expect.poll(() => asked).toEqual([true, false]);
    await window.getByRole("button", { name: "Exit full screen" }).click();
    await expect.poll(() => asked).toEqual([true, false, true]);
    await window.getByRole("button", { name: "Keep on top" }).click();
    await expect.poll(() => asked).toEqual([true, false, true, false]);
  });

  test("shows nothing but the picture until the pointer is over it", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    const page = window.locator("html");
    const button = (name: string) => window.getByRole("button", { name });
    const shows = async (on: boolean) => {
      for (const part of [window.getByText("Ann's screen"), button("Close"), button("Stop")])
        await expect(part.locator("xpath=ancestor::*[contains(@class, 'opacity-0')]")).toHaveCSS(
          "opacity",
          on ? "1" : "0",
        );
    };
    await shows(false);
    await window.mouse.move(20, 200);
    await shows(true);

    // On a Mac our code tells the page about the pointer, and then only that counts.
    await page.evaluate((e) => e.classList.add("told"));
    await shows(false);
    await window.getByRole("main").evaluate((e) => e.classList.add("near"));
    await shows(true);
  });

  test("has a slider for its volume behind an icon", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    const slider = window.getByRole("slider", { name: "Stream volume" });
    const volume = window.locator("label");
    const wide = async () => (await volume.boundingBox())!.width;
    const away = () => window.mouse.move(20, 200);
    await away();
    await expect.poll(wide).toBe(32);
    await volume.hover();
    await expect.poll(wide).toBeGreaterThan(130);
    const { x, y, width, height } = (await slider.boundingBox())!;

    // It stays open while it's dragged, wherever that goes, and no longer.
    await window.mouse.move(x + width / 2, y + height / 2);
    await window.mouse.down();
    await window.mouse.move(20, 200, { steps: 5 });
    await expect(slider).toHaveValue("0");
    expect(await wide()).toBeGreaterThan(130);
    await window.mouse.up();
    await expect.poll(wide).toBe(32);

    await volume.hover();
    await expect.poll(wide).toBeGreaterThan(130);
    await window.mouse.dblclick(x + width / 4, y + height / 2);
    await expect(slider).toHaveValue("100");

    await away();
    await expect.poll(wide).toBe(32);
    await slider.press("ArrowRight");
    await expect(slider).toHaveValue("105");
    await expect.poll(wide).toBeGreaterThan(130);
  });

  test("comes back after the node was away", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    await world.stopNode();
    await expect(window.getByText("Reconnecting")).toBeVisible();
    await world.startNode();
    await bob.sees(window.locator("video"));
  });

  test("closes when the call ends", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    await bob.leave();
    await expect.poll(() => window.isClosed()).toBe(true);
  });

  test("can stop being watched from there", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    await window.getByRole("button", { name: "Stop watching" }).click();
    await expect(bob.button("Watch: Ann's screen")).toBeVisible();
    await expect.poll(() => window.isClosed()).toBe(true);
  });

  test("has a menu in the call", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    await bob.button("Bring back: Ann's screen").click({ button: "right" });
    await expect(bob.page.getByRole("menuitem")).toHaveText(["Bring back", "Stop watching"]);
    await bob.page.getByRole("menuitem", { name: "Stop watching" }).click();
    await expect.poll(() => window.isClosed()).toBe(true);
  });

  test("ends full screen when it leaves by its menu", async ({ world }) => {
    const { bob } = await watching(world, 2);
    const full = () => bob.page.evaluate(() => !!document.fullscreenElement);
    await bob.button("Full screen").first().click();
    await expect.poll(full).toBe(true);
    const video = bob.page.locator("[data-tile] video");
    await expect(video).toHaveCount(1); // the others leave a moment later
    await video.click({ button: "right" });
    const opened = bob.page.waitForEvent("popup");
    await bob.page.getByRole("menuitem", { name: "Open in new window" }).click();
    await opened;
    await expect.poll(full).toBe(false);
  });

  test("takes the shortcuts of the call, and no others", async ({ world }) => {
    const { bob } = await watching(world);
    const window = await popOut(bob);
    await window.locator("video").click();
    await window.keyboard.press("ControlOrMeta+Shift+M");
    await expect(bob.button("Unmute")).toBeVisible();
    await window.keyboard.press("ControlOrMeta+Comma");
    await window.keyboard.press("ControlOrMeta+Shift+M");
    await expect(bob.button("Mute")).toBeVisible();
    await expect(bob.button("Close settings")).toHaveCount(0);
  });

  test("isn't for our own, which would show itself", async ({ world }) => {
    const ann = await world.person("Ann");
    await world.server(ann);
    await ann.join();
    await ann.share();
    await ann.sees(ann.page.getByLabel("Your screen", { exact: true }));
    await expect(ann.button("Full screen")).toHaveCount(1);
    await expect(ann.button("Open in new window")).toHaveCount(0);
  });
});

test("a screen arrives in its own colours", async ({ world }) => {
  const { bob, inCall } = await watching(world);
  await bob.sees(inCall);
  const [red, green, blue] = await inCall.evaluate((v: HTMLVideoElement) => {
    const g = new OffscreenCanvas(1, 1).getContext("2d")!;
    g.drawImage(v, 640, 100, 1, 1, 0, 0, 1, 1);
    return [...g.getImageData(0, 0, 1, 1).data];
  });
  // Ann's is #224. Whoever has to guess what the numbers in a picture mean gets something else.
  for (const [got, want] of [
    [red, 0x22],
    [green, 0x22],
    [blue, 0x44],
  ])
    expect(Math.abs(got - want)).toBeLessThanOrEqual(3);
});

test("a screen's sound arrives in stereo", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share({ sound: true });
  await bob.button("Watch: Ann's screen").click();
  const onlyLeft = ([left, right]: [number, number]) => left > 0.05 && right < left / 10;
  await expect.poll(async () => (await bob.loudness()).filter(onlyLeft).length).toBe(1);
  expect(await ann.bitrates()).toEqual([64, 128]);
  expect(await bob.bitrates()).toEqual([64]);
});

test("a call's first screen starts fast, but not what comes later or a camera", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  /** For each screen and camera of someone, whether their browser was told to start it fast. */
  const told = ({ page }: Person) =>
    page.evaluate(() =>
      window.connections
        .filter((c) => c.remoteDescription?.type === "answer")
        .flatMap((c) => c.remoteDescription!.sdp.split("m=video").slice(1))
        .map((answer) => answer.includes("x-google-start-bitrate=1500")),
    );
  // When only screens with sound asked for this, some of the others didn't move for up to ten
  // seconds: one in twenty, and one in five on Wi-Fi.
  await ann.join();
  await ann.share();
  await expect.poll(() => told(ann)).toEqual([true]);
  // Without it the screen would start over, and with one more all that is known about the line.
  await ann.button("Turn on camera").click();
  await expect.poll(() => told(ann)).toEqual([true, false]);

  // A camera would take it from the voice, and tells the browser more about the line.
  await bob.join();
  await bob.button("Turn on camera").click();
  await expect.poll(() => told(bob)).toEqual([false]);
  await bob.share();
  await expect.poll(() => told(bob)).toEqual([false, false]);
});

test("a game soon has its full size", async ({ world }) => {
  const ann = await world.person("Ann");
  await world.server(ann);
  await ann.join();
  await ann.share();
  await ann.stopSharing();
  // With only her voice for a while, Ann's browser takes the line for a slow one. So the game begins
  // small. By itself it would take more than eight seconds to its full size.
  await ann.page.waitForTimeout(12_000);
  await ann.share({ as: "Games and video", busy: true });
  await expect.poll(() => ann.widths(), { timeout: 5000 }).toEqual([1280]);
});

test("the others close up when someone with a camera leaves", async ({ world }) => {
  const [ann, bob, cat] = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Cat"),
  ];
  await world.server(ann, bob, cat);
  // A screen puts the people in a row below it, and Bob is in the middle of that.
  for (const person of [ann, bob, cat]) await person.join();
  await ann.share();
  await bob.button("Turn on camera").click();
  for (const person of [ann, cat]) await person.sees(person.tile("Bob").locator("video"));

  await bob.leave();
  for (const person of [ann, cat]) {
    await expect(person.tile("Bob")).toBeHidden();
    const gap = async () => {
      const [a, b] = [
        await person.tile("Ann").boundingBox(),
        await person.tile("Cat").boundingBox(),
      ];
      return Math.max(a!.x, b!.x) - Math.min(a!.x + a!.width, b!.x + b!.width);
    };
    await expect.poll(gap).toBeLessThan(12);
  }
});

test("a click on what is large shows all again, and one on something small makes that large", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.button("Turn on camera").click();
  await ann.share();
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  const camera = bob.tile("Ann");
  await bob.sees(screen);
  await bob.sees(camera.locator("video"));

  /** How much wider the screen is than the camera. */
  const wider = async () =>
    (await screen.boundingBox())!.width / (await camera.boundingBox())!.width;
  const click = async () => {
    const { x, y } = (await screen.boundingBox())!;
    await bob.page.mouse.click(x + 20, y + 20);
  };
  await expect.poll(wider).toBeGreaterThan(2);
  await click();
  await expect.poll(wider).toBeCloseTo(1, 1);
  await click();
  await expect.poll(wider).toBeGreaterThan(2);
  await camera.click();
  await expect.poll(wider).toBeLessThan(0.5);
  await camera.click();
  await expect.poll(wider).toBeCloseTo(1, 1);
  await expect(bob.page.getByRole("menuitem")).toHaveCount(0);

  // The first click of two already moves the screen away.
  await click();
  await expect.poll(wider).toBeGreaterThan(2);
  const { x, y, width, height } = (await screen.boundingBox())!;
  await bob.page.mouse.dblclick(x + width - 5, y + height - 5);
  await expect.poll(() => bob.page.evaluate(() => !!document.fullscreenElement)).toBe(true);
});

test("the next screen is large, also after one filled the window", async ({ world }) => {
  const [ann, bob, cat] = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Cat"),
  ];
  await world.server(ann, bob, cat);
  for (const person of [ann, bob, cat]) await person.join();
  const screenOf = (name: string) => bob.page.getByLabel(`${name}'s screen`, { exact: true });
  const isLarge = async (name: string) => {
    await bob.button(`Watch: ${name}'s screen`).click();
    await bob.sees(screenOf(name));
    const wide = async () => (await screenOf(name).boundingBox())!.width;
    const person = async () => (await bob.tile("Ann").boundingBox())!.width;
    await expect.poll(async () => (await wide()) / (await person())).toBeGreaterThan(2);
  };
  await ann.share();
  await isLarge("Ann");

  // Two double clicks, to fill the window and back.
  for (const full of [true, false]) {
    const { x, y } = (await screenOf("Ann").boundingBox())!;
    await bob.page.mouse.dblclick(x + 20, y + 20);
    await expect.poll(() => bob.page.evaluate(() => !!document.fullscreenElement)).toBe(full);
  }
  await ann.stopSharing();
  await expect(screenOf("Ann")).toBeHidden();
  await cat.share();
  await isLarge("Cat");
});

test("a call comes back after the node was away", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share();
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);

  await world.stopNode();
  await expect(bob.page.getByText("Reconnecting").first()).toBeVisible();
  await world.startNode();
  for (const person of [ann, bob])
    await expect.poll(() => person.hearing(), { timeout: 45_000 }).toBe(1);
  await bob.sees(screen);
});

/** What someone outside the call sees of Ann's screen when they rest on its icon in the sidebar. */
async function preview({ page }: Person) {
  await page.mouse.move(500, 300);
  const icon = page.getByRole("complementary").getByText("Sharing a screen").locator("..");
  await icon.hover();
  const card = page.getByRole("dialog", { name: "Ann's screen" });
  const picture = card.getByRole("img", { name: /^The screen/ });
  await expect(picture).toBeVisible();
  return { icon, card, picture, src: await picture.getAttribute("src") };
}

test("people outside a call see an old picture of a screen, whatever they do", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  for (const { page } of [ann, bob]) await page.clock.install();
  await ann.share();
  const { icon, card, picture, src } = await preview(bob);
  await expect(card).toContainText("Just now");
  // It's the screen: dark, with a white bar across the middle.
  const colours = await picture.evaluate((img: HTMLImageElement) => {
    const { naturalWidth: width, naturalHeight: height } = img;
    const g = new OffscreenCanvas(width, height).getContext("2d")!;
    g.drawImage(img, 0, 0);
    const at = (x: number, y: number) => [...g.getImageData(x, y, 1, 1).data.slice(0, 3)];
    const middle = Array.from({ length: width }, (_, x) => Math.min(...at(x, height / 2)));
    return { size: [width, height], corner: at(5, 5), bar: Math.max(...middle) };
  });
  expect(colours.size).toEqual([320, 180]);
  for (const [i, value] of [34, 34, 68].entries())
    expect(Math.abs(colours.corner[i] - value)).toBeLessThan(12);
  expect(colours.bar).toBeGreaterThan(230);

  // Neither asking again nor someone new makes another one.
  await ann.page.clock.fastForward("04:30");
  for (let i = 0; i < 3; i++) {
    await bob.page.clock.fastForward("01:01"); // from then on, the app asks again
    await expect(card).toContainText(`${i + 1} min ago`); // it's still open
    expect((await preview(bob)).src).toBe(src);
  }
  const cat = await world.person("Cat");
  await ann.button("Den's page").first().click();
  await ann.button("Invite").first().click();
  const invite = (await ann.page.getByText(/^sept:/).textContent())!.trim();
  await ann.page.keyboard.press("Escape");
  await cat.button("I have an invite").click();
  await cat.page.getByRole("textbox", { name: "Invite" }).fill(invite);
  await cat.button("Join").click();
  expect((await preview(cat)).src).toBe(src);

  // The clock of whoever shares does.
  await ann.page.clock.fastForward("00:40");
  const later = async () => {
    await bob.page.clock.fastForward("01:01");
    return (await preview(bob)).src;
  };
  await expect.poll(later).not.toBe(src);

  await ann.stopSharing();
  await expect(card).toBeHidden();
  await expect(icon).toBeHidden();
});

test("the picture of a screen stays the same after the node was away", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await ann.share();
  const { src } = await preview(bob);
  await world.stopNode();
  await expect(ann.page.getByText("Reconnecting").first()).toBeVisible();
  await world.startNode();
  await expect(ann.page.getByText("Reconnecting")).toHaveCount(0, { timeout: 45_000 });
  // Bob's app forgot it together with the call, and asks for it again.
  await expect(async () => expect((await preview(bob)).src).toBe(src)).toPass();

  // Joining from there opens the screen, too.
  await bob.page.getByRole("dialog", { name: "Ann's screen" }).getByText("Join").click();
  await bob.sees(bob.page.locator("[data-tile]").getByLabel("Ann's screen", { exact: true }));
  await expect.poll(() => bob.hearing()).toBe(1);
});

test("a call goes over TCP when a network blocks UDP", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann", { udp: false }), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
  expect(await ann.ways()).toEqual(["tcp"]);
  await ann.share();
  await bob.button("Watch: Ann's screen").click();
  await bob.sees(bob.page.getByLabel("Ann's screen", { exact: true }));
});

test("a screen stops when the line is too slow for it, but not when packets get lost", async ({
  world,
}) => {
  const ann = await world.person("Ann");
  const bob = await world.person("Bob", { line: true });
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share({ busy: true });
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);

  // Both sound and pictures are asked for again. The node calls a line too slow from a third on, and
  // loss goes by chance, so this stays well below that.
  bob.line!.loss = 0.2;
  await bob.page.waitForTimeout(8000);
  expect(await bob.asked()).toBeGreaterThan(20);
  await bob.sees(screen);

  bob.line!.loss = 0;
  bob.line!.speed = 400;
  await expect(bob.page.getByText("Your connection is too slow for this screen.")).toBeVisible();
  await expect(screen).toBeHidden();
  await expect.poll(() => bob.hearing()).toBe(1);
  bob.line!.speed = Infinity;
  await bob.button("Watch: Ann's screen").click();
  await bob.sees(screen);
});

test("a screen stays when whoever shares it has the bad line", async ({ world }) => {
  const ann = await world.person("Ann", { line: true });
  const bob = await world.person("Bob");
  const cat = await world.person("Cat");
  await world.server(ann, bob, cat);
  for (const person of [ann, bob, cat]) await person.join();
  await cat.button("Turn on camera").click();
  await bob.sees(bob.tile("Cat").locator("video"));
  await ann.share({ busy: true });
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);

  // Bob misses a lot, but his own line is fine. Cat's camera arrives without any repeats.
  ann.line!.gap = 10;
  await bob.page.waitForTimeout(12_000);
  await expect(screen).toBeVisible();
  ann.line!.gap = 0;
  await bob.sees(screen);
});

test("a slow line gets smaller cameras, and the others the same as before", async ({ world }) => {
  const ann = await world.person("Ann");
  const bob = await world.person("Bob", { line: true });
  const cat = await world.person("Cat");
  await world.server(ann, bob, cat);
  for (const person of [ann, bob, cat]) await person.join();
  for (const person of [ann, cat]) await person.button("Turn on camera").click();
  const lines = (person: Person, of: string) =>
    person
      .tile(of)
      .locator("video")
      .evaluate((v: HTMLVideoElement) => v.videoHeight);
  await expect.poll(() => lines(bob, "Cat")).toBeGreaterThan(360);

  bob.line!.speed = 900;
  for (const name of ["Ann", "Cat"]) {
    await expect.poll(() => lines(bob, name)).toBeLessThanOrEqual(360);
    await bob.sees(bob.tile(name).locator("video"));
  }
  await expect.poll(() => bob.madeUp()).toBeLessThan(0.02);
  expect(await lines(ann, "Cat")).toBeGreaterThan(360);
  await ann.sees(ann.tile("Cat").locator("video"));

  // Alone with Ann, nobody needs a second picture.
  await cat.leave();
  await bob.sees(bob.tile("Ann").locator("video"));
  await expect.poll(() => lines(bob, "Ann")).toBeLessThanOrEqual(360);

  bob.line!.speed = Infinity;
  await bob.tile("Ann").click();
  await expect.poll(() => lines(bob, "Ann")).toBeGreaterThan(360);
});

test("cameras get sharp again a while after a line was too slow", async ({ world }) => {
  test.setTimeout(150_000);
  const ann = await world.person("Ann");
  const bob = await world.person("Bob", { line: true });
  await world.server(ann, bob);
  for (const person of [ann, bob]) await person.join();
  await ann.button("Turn on camera").click();
  const camera = bob.tile("Ann").locator("video");
  const lines = () => camera.evaluate((v: HTMLVideoElement) => v.videoHeight);
  await expect.poll(lines).toBeGreaterThan(360);

  bob.line!.speed = 700;
  await expect.poll(lines, { timeout: 40_000 }).toBeLessThanOrEqual(360);
  bob.line!.speed = Infinity;
  await expect.poll(lines, { timeout: 80_000 }).toBeGreaterThan(360);
  await bob.sees(camera);
});

test("cameras stay smaller for longer if others have the same trouble", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob", { line: true })];
  await world.server(ann, bob);
  await bob.page.clock.install();
  for (const person of [ann, bob]) await person.join();
  await ann.button("Turn on camera").click();
  const camera = bob.tile("Ann").locator("video");
  const lines = () => camera.evaluate((v: HTMLVideoElement) => v.videoHeight);
  await expect.poll(lines).toBeGreaterThan(360);

  // The node says so if several people have trouble at once, which is hard to time here.
  await bob.page.evaluate(() => {
    type Event = { data?: { type?: string; turn?: boolean } };
    const wails = Reflect.get(window, "_wails") as { dispatchWailsEvent(event: Event): void };
    const pass = wails.dispatchWailsEvent;
    wails.dispatchWailsEvent = (event) => {
      if (event.data?.type === "slow") event.data.turn = false;
      pass(event);
    };
  });
  bob.line!.speed = 700;
  await expect.poll(lines, { timeout: 40_000 }).toBeLessThanOrEqual(360);
  bob.line!.speed = Infinity;
  await bob.page.waitForTimeout(8000);
  await bob.page.clock.fastForward("05:00");
  await bob.page.waitForTimeout(5000);
  expect(await lines()).toBeLessThanOrEqual(360);
  const later = async () => {
    await bob.page.clock.fastForward("10:01");
    return lines();
  };
  await expect.poll(later, { intervals: [5000] }).toBeGreaterThan(360);
  await bob.sees(camera);
});

test("a camera goes when the line is too slow for all of them, and the voices stay", async ({
  world,
}) => {
  const ann = await world.person("Ann");
  const bob = await world.person("Bob", { line: true });
  const cat = await world.person("Cat");
  await world.server(ann, bob, cat);
  for (const person of [ann, bob, cat]) await person.join();
  for (const person of [ann, cat]) await person.button("Turn on camera").click();
  for (const name of ["Ann", "Cat"]) await bob.sees(bob.tile(name).locator("video"));

  bob.line!.speed = 500;
  const hidden = bob.page.getByRole("button", { name: "camera hidden" });
  await expect(hidden).toHaveCount(1, { timeout: 40_000 });
  await expect(bob.page.getByText("Your connection is too slow for all cameras.")).toBeVisible();
  await expect.poll(() => bob.madeUp()).toBeLessThan(0.02);
  await bob.sees(bob.page.locator("[data-tile] video").first());

  bob.line!.speed = Infinity;
  const [gone] = await hidden.all();
  await gone.click({ button: "right" });
  await bob.page.getByRole("menuitem", { name: "Show camera" }).click();
  for (const name of ["Ann", "Cat"]) await bob.sees(bob.tile(name).locator("video"));
});

test("a voice has no holes when packets get lost in a row", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob", { line: true })];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await expect.poll(() => ann.hearing()).toBe(1);
  bob.line!.gap = 3;
  await expect.poll(() => ann.madeUp()).toBeLessThan(0.02);
});

test("gaps make a voice wait longer, but not for what got lost", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob", { line: true })];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await expect.poll(async () => [await ann.stores(), await bob.stores()]).toEqual([[0], [0]]);
  bob.line!.gap = 10; // more than the copies make up for
  await expect.poll(() => ann.stores()).toEqual([100]);
  await ann.page.waitForTimeout(3000);
  expect(await ann.stores()).toEqual([100]);
  bob.line!.gap = 0;
  await expect
    .poll(() => {
      bob.line!.pause += 50; // or the browser gets used to them by itself
      return bob.stores();
    })
    .toEqual([160]);
});

test("the app says so when nothing arrives any more", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob", { line: true })];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await expect(bob.button(/Good connection/).first()).toBeVisible();
  bob.line!.loss = 1;
  await expect(bob.button(/Poor connection/).first()).toBeVisible({ timeout: 12_000 });
});

test("a call moves to the device where someone joins it last", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  const phone = await world.device(ann, "Ann's phone");
  await ann.join();
  await bob.join();
  await expect.poll(() => bob.hearing()).toBe(1);

  await phone.join();
  await expect(ann.page.getByText("You're in the call on another device now.")).toBeVisible();
  await expect(ann.button("Leave call")).toBeHidden();
  await expect(bob.tile("Ann")).toHaveCount(1);
  await expect.poll(() => bob.hearing()).toBe(1);
  await expect.poll(() => phone.hearing()).toBe(1);
});

test("nobody gets into a call without encryption", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.page.route("**/e2ee.worker*", (route) => route.abort());
  await bob.channel("Lounge").click();
  await expect(bob.page.getByText("Encryption didn't start. Try again.")).toBeVisible();
  await expect(bob.button("Leave call")).toBeHidden();
  await bob.page.unroute("**/e2ee.worker*");
  await bob.join();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
});

test("nothing keeps a computer awake after a call", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await bob.join();
  for (let i = 0; i < 2; i++) {
    await ann.join();
    await expect.poll(() => ann.hearing()).toBe(1);
    await ann.leave();
    await expect.poll(() => ann.running(), { timeout: 5000 }).toBe(0);
  }
});

test("sounds tell what happens in a call", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.newVoiceChannel("Office");
  await expect(bob.channel("Office")).toBeVisible();

  await ann.join();
  expect(await ann.heard()).toEqual(["join"]);
  await bob.join();
  expect(await bob.heard()).toEqual(["join"]);
  expect(await ann.heard()).toEqual(["join"]);
  await ann.share();
  expect(await bob.heard()).toEqual(["live"]);
  await ann.stopSharing();
  await bob.join("Office"); // straight from one call to the other
  expect(await bob.heard()).toEqual(["join"]);
  expect(await ann.heard()).toEqual(["leave"]);
  await bob.leave();
  expect(await bob.heard()).toEqual(["hangup"]);
});

test("going straight to another call brings its sound, screens and cameras", async ({ world }) => {
  const [ann, bob, cat] = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Cat"),
  ];
  await world.server(ann, bob, cat);
  await ann.newVoiceChannel("Office");
  for (const person of [bob, cat]) await person.join();
  await bob.share();
  await cat.button("Turn on camera").click();
  await cat.button("Turn off camera").waitFor();

  await ann.join("Office");
  await ann.join("Lounge");
  await expect.poll(() => ann.hearing()).toBe(2);
  await ann.sees(ann.tile("Cat").locator("video"));
  const screen = ann.page.getByLabel("Bob's screen", { exact: true });
  await expect(screen).toBeHidden(); // screens only open with a click
  await ann.button("Watch: Bob's screen").click();
  await ann.sees(screen);
  for (const person of [bob, cat]) await expect.poll(() => person.hearing()).toBe(2);

  await ann.leave();
  await ann.join("Lounge");
  await ann.sees(ann.tile("Cat").locator("video"));
  await expect(screen).toBeHidden(); // also when we watched it before
});

test("the microphone stays on from call to call, and goes off with the last", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.newVoiceChannel("Office");
  await expect(bob.channel("Office")).toBeVisible();
  await bob.join("Office");
  await ann.join("Lounge");
  await ann.button("Mute").click();

  // The page shows the new call at once, also when the app is slow to answer.
  await ann.page.route("**/wails/runtime", async (route) => {
    await ann.page.waitForTimeout(1000);
    await route.continue();
  });
  await ann.channel("Office").click();
  await expect(ann.page.getByText("Connecting").first()).toBeVisible({ timeout: 500 });
  await ann.page.unrouteAll({ behavior: "wait" });
  await expect(bob.tile("Ann")).toHaveAccessibleName("Ann, muted");
  await expect.poll(() => ann.hearing()).toBe(1);
  expect(await bob.hearing()).toBe(0);
  await ann.button("Unmute").click();
  await expect.poll(() => bob.hearing()).toBe(1);
  expect(await ann.microphones()).toEqual([true]);

  await ann.channel("Lounge").click();
  await ann.leave(); // on the way there
  expect(await ann.microphones()).toEqual([false]);
  await expect.poll(() => ann.running(), { timeout: 5000 }).toBe(0);
  await expect(bob.tile("Ann")).toBeHidden();
  await ann.join("Office");
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
});

test("a screen that was only just shared stays behind when going to another call", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.newVoiceChannel("Office");
  await expect(bob.channel("Office")).toBeVisible();
  await bob.join("Office");
  await ann.join("Lounge");
  // The node hasn't answered yet when she leaves.
  await ann.page.route("**/wails/runtime", (route) =>
    route.request().postData()?.includes("v=0") ? route.fulfill({ json: null }) : route.continue(),
  );
  await ann.button("Share your screen").click();
  await ann.page.getByRole("menuitem", { name: "Balanced" }).click();
  await ann.page.waitForTimeout(500);
  await ann.page.unrouteAll({ behavior: "wait" });
  await ann.join("Office");
  await expect(bob.tile("Ann")).toBeVisible();
  await expect.poll(() => bob.hearing()).toBe(1);
  await expect(bob.button("Watch: Ann's screen")).toBeHidden();
});

test("a headset is used as soon as it's there, unless another microphone is chosen", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.plug("Built in");
  for (const person of [ann, bob]) await person.join();
  await ann.button("Mute").click();
  await ann.plug("Headset", "Built in");
  await expect.poll(() => ann.using()).toBe("Headset");
  expect(await bob.hearing()).toBe(0);
  await ann.button("Unmute").click();
  await expect.poll(() => bob.hearing()).toBe(1);
  await ann.plug("Built in");
  await expect.poll(() => ann.using()).toBe("Built in");
  await expect.poll(() => bob.hearing()).toBe(1);
  expect(await ann.microphones()).toEqual([false, false, true]); // none for nothing

  await ann.button("Settings").first().click();
  await ann.button("Voice and video").first().click();
  await ann.choose("Microphone", "Built in");
  await expect.poll(() => ann.microphones()).toHaveLength(4);
  await ann.plug("Headset", "Built in");
  await ann.page.waitForTimeout(1500);
  expect(await ann.using()).toBe("Built in");
  expect(await ann.microphones()).toHaveLength(4);
});

test("what is chosen for the microphone counts at once", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.button("Settings").first().click();
  await ann.button("Voice and video").first().click();
  const settings = [
    ["Noise suppression", "noiseSuppression"],
    ["Echo cancellation", "echoCancellation"],
    ["Automatic volume", "autoGainControl"],
  ] as const;
  for (const [name, setting] of settings) {
    for (const on of [false, true]) {
      await ann.page.getByRole("switch", { name }).click();
      await expect.poll(() => ann.capturing(setting)).toEqual([on]);
    }
  }
  // Also those that change before the microphone is on again.
  for (const on of [false, true]) {
    for (const [name] of settings) {
      await ann.page.getByRole("switch", { name }).click();
      await ann.page.waitForTimeout(100);
    }
    await ann.page.waitForTimeout(2000);
    for (const [, setting] of settings) expect(await ann.capturing(setting)).toEqual([on]);
  }
  await expect.poll(() => bob.hearing()).toBe(1);
});

test("a voice plays on the chosen speakers, however loud it is", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await bob.tile("Ann").click({ button: "right" });
  await bob.page.getByRole("slider").fill("150");
  await bob.page.keyboard.press("Escape");
  await expect.poll(() => bob.playsOn()).toBe("System default");

  await bob.button("Settings").first().click();
  await bob.button("Voice and video").first().click();
  for (const speakers of ["Fake Audio Output 1", "Fake Audio Output 2", "System default"]) {
    await bob.choose("Speakers", speakers);
    await expect.poll(() => bob.playsOn()).toBe(speakers);
  }
});

test("someone who is removed is out of the call, and the others go on", async ({ world }) => {
  const people = [
    await world.person("Ann"),
    await world.person("Bob"),
    await world.person("Mallory"),
  ];
  const [ann, bob, mallory] = people;
  await world.server(ann, bob, mallory);
  for (const person of people) await person.join();
  for (const person of people) await expect.poll(() => person.hearing()).toBe(2);
  await ann.share();
  await bob.button("Watch: Ann's screen").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);
  await mallory.tile("Bob").click();
  await mallory.page.getByRole("menuitem", { name: "Open beside" }).click();
  const remove = async (who: string) => {
    await ann.tile(who).click();
    await ann.page.getByRole("menuitem", { name: "Remove from Den" }).click();
    await ann.button("Remove").click();
    await expect(ann.tile(who)).toBeHidden();
  };
  const notice = { name: "You were removed from Den" };

  await remove("Mallory");
  await expect(mallory.page.getByText("You aren't in Den any more.")).toBeVisible();
  await expect.poll(() => mallory.running()).toBe(0);
  await expect(mallory.button("Leave call")).toBeHidden();
  await expect(mallory.channel("general")).toBeHidden();
  await expect(mallory.page.getByRole("heading", notice)).toBeVisible();
  await mallory.button("Remove from sidebar").click();
  await expect(mallory.button(/^Den/)).toBeHidden();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
  await bob.sees(screen);

  await remove("Bob");
  await expect(bob.page.getByRole("heading", notice)).toBeVisible();
  await expect.poll(() => bob.running()).toBe(0);
  await ann.openPage();
  await expect(ann.page.getByRole("heading", { name: "Members 1" })).toBeVisible();
  await expect(ann.page.getByRole("heading", { name: /^Offline/ })).toBeHidden();
});

test("a call goes on with a new key, also for someone with a slow page", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob, await world.person("Cat"));
  for (const person of [ann, bob]) await person.join();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);

  // Bob is in the new call long before Ann's page has its key.
  await ann.page.route("**/wails/runtime", async (route) => {
    await ann.page.waitForTimeout(1500);
    await route.continue();
  });
  await ann.remove("Cat");
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);

  // Whoever joins now only knows the new key, so the others have to use it too.
  await bob.leave();
  await bob.join();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
  await ann.page.unrouteAll({ behavior: "wait" });
});
