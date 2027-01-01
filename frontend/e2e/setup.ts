import type { Page } from "@playwright/test";
import { once } from "node:events";
import { createServer, type AddressInfo } from "node:net";
import { covers, expect, methodOf, test, type Person } from "./world";

declare global {
  interface Window {
    opened: MediaStreamTrack[];
  }
}

/** Keeps every microphone and camera that the page opens from now on. */
const watch = (page: Page) =>
  page.evaluate(() => {
    window.opened = [];
    const open = navigator.mediaDevices.getUserMedia;
    navigator.mediaDevices.getUserMedia = async (wanted) => {
      const stream = await open(wanted);
      window.opened.push(...stream.getTracks());
      return stream;
    };
  });
const opened = (page: Page) =>
  page.evaluate(() => window.opened.map((t) => `${t.kind} ${t.readyState}`));

/** What someone who is in a server already does with an invite to another. */
const accept = async ({ page }: Person, invite: string) => {
  await page.getByRole("button", { name: "Add a server" }).click();
  await page.getByRole("tab", { name: "Join" }).click();
  await page.getByRole("textbox", { name: "Invite" }).fill(invite);
  await page.getByRole("dialog").getByRole("button", { name: "Join" }).click();
};

/** A picture of a single point. */
const picture = {
  name: "me.png",
  mimeType: "image/png",
  buffer: Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==",
    "base64",
  ),
};

test("someone new sets Sept up once, and nothing stays on", async ({ world }) => {
  const ann = await world.newcomer("Ann", { system: "Macintosh" });
  const { page } = ann;
  await watch(page);

  // By keyboard: any key ends the beginning, and Enter goes on.
  await expect(page.getByRole("heading", { name: "Sept" })).toBeFocused();
  await page.keyboard.press("a");
  await expect(ann.button("Continue")).toBeVisible({ timeout: 2000 });
  for (const title of [/key/, /Messages/, /Calls/, /may Sept use/]) {
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { name: title })).toBeFocused();
  }
  expect(await opened(page)).toEqual([]);

  // The microphone is on while someone looks at the hills, and the camera never.
  await ann.button("Allow Microphone").click();
  await expect(page.getByText("Say something")).toBeVisible();
  await ann.button("Allow Camera").click();
  await expect(page.getByText("off again")).toBeVisible();
  expect(await opened(page)).toEqual(["audio live", "video ended"]);
  await ann.button("Continue").click();
  await expect(page.getByPlaceholder("Name")).toBeFocused();
  expect(await opened(page)).toEqual(["audio ended", "video ended"]);

  // Going back keeps the name and the picture.
  await page.keyboard.type("Ann");
  await page.locator("input[type=file]").setInputFiles(picture);
  await expect(page.getByText("Choose another picture")).toBeVisible();
  await ann.button("Back").click();
  await ann.button("Continue").click();
  await expect(page.getByPlaceholder("Name")).toHaveValue("Ann");
  await expect(page.getByText("Choose another picture")).toBeVisible();
  await page.getByPlaceholder("Name").press("Enter");
  await expect(page.getByRole("heading", { name: "Save these 12 words" })).toBeFocused();
  await expect(page.locator("ol > li")).toHaveCount(12);
  const words = await page.locator("ol").textContent();
  await ann.button("Back").click();
  await page.getByPlaceholder("Name").press("Enter");
  await expect(page.locator("ol")).toHaveText(words!); // they may have them on paper already
  await ann.button("Skip").click();
  await expect(page.getByRole("heading", { name: "Hi Ann" })).toBeVisible();
  await expect(page.locator("[data-own-picture] img")).toBeVisible();
  await expect(page.getByPlaceholder("Name")).toBeHidden();

  await page.reload();
  await expect(page.getByRole("heading", { name: "Hi Ann" })).toBeVisible();
  await expect(ann.button("Skip")).toBeHidden();
});

test("an old invite lets nobody in, and says what to do", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  const cat = await world.person("Cat");
  await world.server(ann, bob, cat);
  await ann.button("Add a server").click();
  await ann.page.getByRole("textbox", { name: "Name" }).fill("Shed");
  await ann.button("Create").click();
  const link = ann.page.getByText(/^sept:/);
  const first = (await link.textContent())!.trim();
  await ann.page.keyboard.press("Escape");
  await ann.button("Invite").click();
  await ann.button("Stop earlier invites").click();
  await expect(ann.page.getByText("Earlier invites stopped")).toBeVisible();
  await expect(ann.button("Stop earlier invites")).toBeHidden();
  const invite = (await link.textContent())!.trim();
  await accept(bob, first);
  await expect(bob.page.getByRole("alert")).toHaveText(/^This invite doesn't work any more/);
  await bob.page.keyboard.press("Escape");

  await ann.page.keyboard.press("Escape");
  await accept(cat, invite);
  await expect(cat.button("Shed's page")).toBeVisible();
  await ann.remove("Cat", "Shed");

  await accept(bob, invite);
  const notice = bob.page.getByRole("heading", { name: "You need a new invite to Shed" });
  await expect(notice).toBeVisible();
  await bob.channel("general").click();
  await expect(notice).toBeHidden();
  await bob.button(/^Shed You aren't in it/).click();
  await expect(notice).toBeVisible();
  await bob.button("Remove from sidebar").click();
  await expect(bob.button(/^Shed/)).toBeHidden();
  await expect(bob.page.getByRole("heading", { name: "Den", exact: true })).toBeVisible();
});

/** Makes one more server, and returns an invite to it. */
const newShed = async (person: Person) => {
  await person.button("Add a server").click();
  await person.page.getByRole("textbox", { name: "Name" }).fill("Shed");
  await person.button("Create").click();
  const invite = (await person.page.getByText(/^sept:/).textContent())!.trim();
  await person.page.keyboard.press("Escape");
  return invite;
};

/** An invite in a chat. */
const card = (who: Person, name: string) => who.page.getByRole("group", { name });

test("an invite in a chat shows what it leads to, and a click joins", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await newShed(ann);
  await ann.button("Edit").click();
  const dialog = ann.page.getByRole("dialog");
  await dialog.getByLabel("Choose the icon").setInputFiles(picture);
  await expect(ann.button("Remove the icon")).toBeVisible();
  await ann.page.keyboard.press("Escape");
  await ann.button("Invite").click();
  const invite = (await ann.page.getByText(/^sept:/).textContent())!.trim();

  await bob.channel("general").click();
  await write(bob, `there is a shed: ${invite}`);
  const shed = card(bob, "Shed");
  await expect(shed.locator("img")).toHaveJSProperty("naturalWidth", 96);
  await expect(bob.page.getByText("sept://")).toHaveCount(0);
  await expect(bob.button("Shed's page")).toBeHidden();
  // Also from a window that only has the chat. The main one shows the server then.
  await popOut(bob, "general");
  const own = await world.chatWindow(bob);
  await card(own, "Shed").getByRole("button", { name: "Join" }).click();
  await expect(bob.page.getByRole("heading", { name: "Shed", exact: true })).toBeVisible();
  await bob.channel("general").first().click();
  await shed.getByRole("button", { name: "Open" }).click();
  await expect(bob.page.getByRole("heading", { name: "Shed", exact: true })).toBeVisible();

  // It only asks another node than that of the chat after a click.
  let came = 0;
  const trap = createServer((socket) => {
    came++;
    socket.destroy();
  });
  await once(trap.listen(0, "127.0.0.1"), "listening");
  const { port } = trap.address() as AddressInfo;
  await bob.channel("general").first().click();
  await write(bob, invite.replace(/@.*/, `@127.0.0.1:${port}`));
  const other = card(bob, "Invite to a server").filter({ hasText: `127.0.0.1:${port}` });
  await expect(other).toBeVisible();
  await bob.page.waitForTimeout(1000);
  expect(came).toBe(0);
  await other.getByRole("button", { name: "Show" }).click();
  await expect(other).toContainText("can't be reached");
  expect(came).toBeGreaterThan(0);
  trap.close();

  // Open never joins once more, also while there is no connection.
  const join = methodOf("JoinServer", "app");
  let joined = 0;
  await bob.page.route("**/wails/runtime", (route) => {
    if (route.request().postDataJSON().args?.methodID === join) joined++;
    return route.fallback();
  });
  await world.stopNode();
  const lost = bob.page.getByRole("status").filter({ hasText: "Reconnecting" });
  await expect(lost).toHaveCount(2); // both servers
  await shed.getByRole("button", { name: "Open" }).click();
  await expect(bob.page.getByRole("heading", { name: "Shed", exact: true })).toBeVisible();
  expect(joined).toBe(0);
});

test("an invite in a chat goes by keyboard too, and shows what has changed", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  const invite = await newShed(ann);
  // The chat knows its node by another name, so the app doesn't ask by itself.
  await write(bob, invite.replace("127.0.0.1", "localhost"));
  const shed = card(bob, "Shed");
  await expect(card(bob, "Invite to a server")).toContainText("localhost");
  await card(bob, "Invite to a server").getByRole("button", { name: "Show" }).focus();
  await bob.page.keyboard.down("Enter");
  const join = shed.getByRole("button", { name: "Join" });
  await expect(join).toBeFocused();
  await expect(join).toBeEnabled();
  await bob.page.keyboard.down("Enter"); // as it's still down
  await bob.page.waitForTimeout(500);
  await bob.page.keyboard.up("Enter");
  await expect(bob.button("Shed's page")).toBeHidden();

  // It ended since then.
  await ann.button("Invite").click();
  await ann.button("Stop earlier invites").click();
  await expect(ann.button("Stop earlier invites")).toBeHidden();
  const second = (await ann.page.getByText(/^sept:/).textContent())!.trim();
  await bob.page.keyboard.press("Enter");
  const ended = card(bob, "Invite to a server").filter({ hasText: "It doesn't work any more" });
  await expect(ended).toBeVisible();
  await expect(ended.getByRole("button")).toBeHidden();

  // The app doesn't answer once, and does when someone looks again.
  const read = methodOf("ReadInvite", "app");
  let answers = false;
  await bob.page.route("**/wails/runtime", (route) =>
    answers || route.request().postDataJSON().args?.methodID !== read
      ? route.fallback()
      : route.fulfill({ status: 500, body: "the app is busy" }),
  );
  await write(bob, second);
  const last = bob.page.locator("[data-invite]").last();
  await expect(last).toContainText(/busy/);
  answers = true;
  await last.evaluate((e) => (e.style.display = "none"));
  await bob.page.waitForTimeout(300);
  await last.evaluate((e) => (e.style.display = ""));
  await expect(shed.getByRole("button", { name: "Join" })).toBeVisible();
  await expect(last).not.toContainText(/busy/);
});

test("someone who set Sept up twice is removed as both, and stays out", async ({ world }) => {
  const [ann, liv] = [await world.person("Ann"), await world.person("Liv")];
  const laptop = await world.newcomer("Liv's laptop");
  await laptop.button("Skip").click();
  await laptop.page.getByPlaceholder("Name").fill("Liv");
  await laptop.button("Continue").click();
  await laptop.button("Skip").click();
  await world.server(ann, liv, laptop, await world.person("Cat"));
  await ann.channel("general").click();
  await ann.page.getByRole("textbox", { name: "Message general" }).fill("soup at six");
  await ann.page.keyboard.press("Enter");
  for (const person of [liv, laptop]) {
    await person.channel("general").click();
    await expect(person.page.getByText("soup at six")).toBeVisible();
  }

  const dialog = (name: string) => ann.page.getByRole("dialog", { name });
  const item = (name: string) => ann.page.getByRole("menuitem", { name });
  await ann.openPage();
  await expect(ann.page.getByRole("heading", { name: "Members 4" })).toBeVisible();
  await expect(ann.button("Liv")).toHaveCount(2);
  await ann.button("Liv").first().click();
  const question = dialog("Remove Liv from Den?");
  const remove = question.getByRole("button", { name: "Remove" });
  // The second click of a double click in the menu can land on the question's button, which
  // has the focus, and isn't an answer. A quick one after that is.
  await item("Remove from Den").evaluate(async (button: HTMLElement) => {
    button.click();
    await new Promise(requestAnimationFrame);
    const second = new MouseEvent("click", { detail: 2, bubbles: true });
    document.activeElement!.dispatchEvent(second);
  });
  await question.getByText("Also remove the other Liv").click();
  await ann.page.waitForTimeout(400);
  await remove.dispatchEvent("click", { detail: 3 });
  for (const { page } of [liv, laptop]) {
    await expect(page.getByRole("heading", { name: "You were removed from Den" })).toBeVisible();
    await expect(page.getByText("soup at six")).toBeHidden();
  }

  // A new invite is no way back, whether it has the same key or a newer one.
  await expect(ann.page.getByRole("heading", { name: "Members 2" })).toBeVisible();
  const invite = async () => {
    await ann.button("Invite").click();
    const text = await dialog("Invite people to Den")
      .getByText(/^sept:/)
      .textContent();
    await ann.page.keyboard.press("Escape");
    return text!.trim();
  };
  await accept(liv, await invite());
  await expect(liv.page.getByRole("alert")).toHaveText("The owner removed you from this server");
  await ann.remove("Cat");
  await accept(laptop, await invite());
  await laptop.page.waitForTimeout(1500);
  await expect(
    laptop.page.getByRole("heading", { name: "You were removed from Den" }),
  ).toBeVisible();
  await expect(laptop.page.getByText("soup at six")).toBeHidden();
});

/** Writes in a channel, or to someone in private. */
const write = async (person: Person, text: string, to = "general") => {
  const tab = to === "general" ? "Servers" : "People";
  await person.button(tab).first().click();
  await person.channel(to).click();
  await person.page.getByRole("textbox", { name: `Message ${to}` }).fill(text);
  await person.page.keyboard.press("Enter");
};

test("a second device is the same person, until it's removed", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  const phone = await world.device(ann, "Ann's phone");
  await write(ann, "from the desk");
  await write(phone, "from the sofa");
  await write(bob, "hi both");
  for (const { page } of [ann, phone, bob])
    for (const text of ["from the desk", "from the sofa", "hi both"])
      await expect(page.getByText(text)).toBeVisible();
  await bob.button("People").first().click();
  const people = bob.page.getByRole("complementary").getByRole("button", { name: /^Ann/ });
  await expect(people).toHaveCount(1);
  await bob.button("Servers").first().click();

  // The first one can remove others from the start.
  await ann.button("Settings").first().click();
  await ann.button("Profile").first().click();
  await ann.button(/^Remove /).click();
  await ann.page.getByRole("dialog").getByRole("button", { name: "Remove" }).click();
  await expect(phone.page.getByRole("heading", { name: "This device was removed" })).toBeVisible();
  await expect(ann.button(/^Remove /)).toBeHidden();
  await ann.button("Close settings").click();
  await write(bob, "still there?");
  await write(ann, "only the desk");
  await expect(bob.page.getByText("only the desk")).toBeVisible();
  await expect(ann.page.getByText("still there?")).toBeVisible();
  await phone.page.reload();
  await expect(phone.page.getByRole("heading", { name: "This device was removed" })).toBeVisible();
});

test("twelve words show that it's still them, once someone lost their device", async ({
  world,
}) => {
  const [ann, bob] = [await world.newcomer("Ann"), await world.person("Bob")];
  await ann.button("Skip").click();
  await ann.page.getByPlaceholder("Name").fill("Ann");
  await ann.button("Continue").click();
  await expect(ann.page.getByRole("listitem")).toHaveCount(12);
  const shown = await ann.page.getByRole("listitem").allTextContents();
  const words = shown.map((word) => word.replace(/[^a-z]/g, ""));
  await ann.button("I saved them").click();
  await expect(ann.page.getByRole("listitem")).toHaveCount(0);
  const question = await ann.page.getByRole("heading", { name: /^What is word/ }).textContent();
  const asked = Number(/\d+/.exec(question!));
  await ann.page.keyboard.type("sept");
  await ann.page.keyboard.press("Enter");
  await expect(ann.page.getByRole("alert")).toHaveText(`That isn't word ${asked}.`);
  await ann.page.getByRole("textbox").fill(` ${words[asked - 1].toUpperCase()}`);
  await ann.button("Continue").click();
  await expect(ann.page.getByRole("heading", { name: "Hi Ann" })).toBeVisible();
  await world.server(ann, bob);
  await write(bob, "where are you?");
  await write(ann, "cake?", "Bob");
  await write(bob, "yes please", "Ann");

  const laptop = await world.newcomer("Ann's laptop");
  await laptop.button("Skip").click();
  await laptop.button("I already use Sept").click();
  const dialog = laptop.page.getByRole("dialog");
  const entered = dialog.getByRole("textbox", { name: "12 words" });
  await entered.fill(words.slice(1).join(" "));
  await dialog.getByRole("textbox", { name: "Name" }).fill("Ann");
  await laptop.page.keyboard.press("Enter");
  await expect(dialog.getByRole("alert")).toHaveText("It takes 12 words, and these are 11");
  await entered.fill(words.join(","));
  await dialog.getByRole("button", { name: "Continue" }).click();
  await expect(laptop.page.getByText("Welcome back")).toBeVisible();
  await world.settle(laptop);

  await bob.button("Servers").first().click();
  await bob.openPage();
  await bob.button("Invite").click();
  await accept(laptop, (await bob.page.getByText(/^sept:/).textContent())!);
  await bob.page.keyboard.press("Escape");
  await write(laptop, "still me", "Bob"); // before their chat is back
  await expect(laptop.page.getByText("yes please")).toBeVisible();
  await bob.button("People").first().click();
  await bob.channel("Ann").click();
  await expect(bob.page.getByText("still me")).toBeVisible();
  await laptop.button("Remove them").click();
  await dialog.getByRole("button", { name: "Remove" }).click();
  await expect(ann.page.getByRole("heading", { name: "This device was removed" })).toBeVisible();
  await write(laptop, "back again");
  await expect(laptop.page.getByText("where are you?")).toBeVisible();
  await bob.button("Servers").first().click();
  await bob.channel("general").click();
  await expect(bob.page.getByText("back again")).toBeVisible();
});

test("the sidebar can go, and a nub at the edge of the window brings it back", async ({
  world,
}) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  const { page } = ann;
  const sidebar = page.getByRole("complementary", { name: "Sidebar" });
  const left = async () => (await page.getByRole("main").boundingBox())?.x;
  const wide = await left();
  await page.mouse.move(600, 300);
  await page.keyboard.press("ControlOrMeta+s");
  await expect(sidebar).toBeHidden();
  await expect.poll(left).toBeLessThan(10);

  // The pointer alone brings nothing out. A search does, over the chat, until something is chosen.
  await page.mouse.move(4, 200);
  await page.waitForTimeout(500);
  await expect(sidebar).toBeHidden();
  await page.keyboard.press("ControlOrMeta+k");
  await expect(ann.page.getByRole("textbox", { name: "Search" })).toBeFocused();
  await ann.channel("general").click();
  await expect(sidebar).toBeHidden();
  await expect(page.getByRole("heading", { name: "general" })).toBeVisible();
  expect(await left()).toBeLessThan(10);
  await page.keyboard.press("ControlOrMeta+k");
  await expect(ann.button("Keep sidebar")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(sidebar).toBeHidden();

  // It says so if something waits there, and stays away until someone wants it back.
  await ann.button("Den's page").click();
  await write(bob, "@Ann soup is ready");
  await expect(ann.button("Show sidebar, 1 unread message")).toHaveText("1");
  await page.reload();
  await ann.button(/^Show sidebar/).click();
  await expect(sidebar).toBeVisible();
  await expect.poll(left).toBe(wide);

  // The grip can also be dragged, and the nub pulls the sidebar out as far as it goes.
  const pull = async (name: string | RegExp, by: number) => {
    const box = (await ann.button(name).last().boundingBox())!;
    await page.mouse.move(box.x + 4, box.y + 20);
    await page.mouse.down();
    await page.mouse.move(box.x + 4 + by, box.y + 20, { steps: 5 });
    await page.mouse.up();
  };
  await pull("Hide sidebar", 60);
  await expect.poll(left).toBe(wide! + 60);
  await page.keyboard.press("ControlOrMeta+s");
  await expect(sidebar).toBeHidden();
  await pull(/^Show sidebar/, 60);
  await expect(sidebar).toBeHidden();
  await pull(/^Show sidebar/, 300);
  await expect(sidebar).toBeVisible();
  await expect.poll(left).toBe(308);
});

/** Opens a channel or a chat in a window of its own, as someone does without dragging it. */
const popOut = async (person: Person, what: string) => {
  await person.channel(what).click({ button: "right" });
  await person.page.getByRole("menuitem", { name: "Open in its own window" }).click();
};

test("a channel in a window of its own is in the main one as well", async ({ world }) => {
  const [ann, bob] = [
    await world.person("Ann", { system: "Macintosh" }),
    await world.person("Bob"),
  ];
  await world.server(ann, bob);
  await ann.channel("general").click();
  const here = ann.page.getByRole("textbox", { name: "Message general" });
  await here.fill("half a thought");
  await popOut(ann, "general");

  // What was being written came along, and there is nothing but the chat.
  const own = await world.chatWindow(ann);
  const there = own.page.getByRole("textbox", { name: "Message general" });
  await expect(there).toHaveValue("half a thought");
  await expect(here).toHaveValue("");
  await expect(own.page.getByRole("complementary")).toBeHidden();

  // Whoever looks at it there has read it. So the main window has no mark, and is quiet.
  await ann.openPage();
  await ann.heard();
  await write(bob, "@Ann soup is ready");
  await expect(own.page.getByText("soup is ready")).toBeVisible();
  expect(await ann.heard()).toEqual([]);
  await expect(ann.channel("general").locator("[data-mark]")).toBeHidden();

  // Once nobody looks at it, the main window tells about it, and nobody else.
  await own.page.evaluate(() => {
    document.hasFocus = () => false;
    dispatchEvent(new Event("blur"));
  });
  await write(bob, "@Ann it's getting cold");
  await expect(ann.channel("general").locator("[data-mark]")).toBeVisible();
  expect(await ann.heard()).toHaveLength(1);
  expect(await own.heard()).toEqual([]);

  // The main window shows it as well, and each has its own text in the making.
  await ann.channel("general").click();
  await expect(ann.page.getByText("soup is ready")).toBeVisible();
  await here.fill("first");
  await there.fill("coming");
  await own.page.keyboard.press("Enter");
  await expect(bob.page.getByText("coming")).toBeVisible();
  await expect(ann.page.getByText("coming")).toBeVisible();
  await expect(here).toHaveValue("first");

  // What isn't about the chat opens in the main window, and keys for the sidebar do nothing.
  await own.page.keyboard.press("Meta+s");
  await own.page.keyboard.press("Meta+k");
  await expect(ann.page.getByRole("textbox", { name: "Search" })).toBeFocused();
  await expect(ann.page.getByRole("complementary", { name: "Sidebar" })).toBeVisible();
  await ann.page.keyboard.press("Escape");

  // Its header closes it. It asks before a file is lost, and its text goes after ours.
  await there.fill("second");
  await own.page.locator("input[type=file]").setInputFiles(picture);
  await own.button("Close window").click();
  const dialog = own.page.getByRole("dialog", { name: "Close this window?" });
  await dialog.getByRole("button", { name: "Close window" }).click();
  await expect(here).toHaveValue("first\nsecond");
});

test("a private chat in a window of its own", async ({ world }) => {
  const ann = await world.person("Ann", { system: "X11; Linux x86_64" });
  const bob = await world.person("Bob");
  await world.server(ann, bob);
  await ann.button("People").first().click();
  await popOut(ann, "Bob");
  const own = await world.chatWindow(ann);
  await own.page.getByRole("textbox", { name: "Message Bob" }).fill("lunch?");
  await own.page.keyboard.press("Enter");
  await write(bob, "in ten minutes", "Ann"); // which accepts the chat
  await expect(own.page.getByText("in ten minutes")).toBeVisible();
  await expect(own.button("Close window")).toBeHidden(); // Linux has a title bar for that

  // The window itself doesn't offer another one. The main one brings it to the front.
  await own.page.getByRole("button", { name: /Bob/ }).first().click();
  await expect(own.page.getByRole("menuitem", { name: "Copy ID" })).toBeVisible();
  await expect(own.page.getByRole("menuitem", { name: /Open/ })).toBeHidden();
  await own.page.keyboard.press("Escape");
  await own.page.getByRole("textbox", { name: "Message Bob" }).fill("see you there");
  await popOut(ann, "Bob");
  await ann.channel("Bob").click();
  await expect(ann.page.getByText("in ten minutes")).toBeVisible();
  await expect(ann.page.getByRole("textbox", { name: "Message Bob" })).toHaveValue("");
});

test("a channel that is carried out of the window gets one of its own", async ({ world }) => {
  const ann = await world.person("Ann", { system: "Macintosh" });
  await world.server(ann);
  const windows = () =>
    ann.page.evaluate(() => Object.keys(localStorage).filter((k) => k.includes("passed/")));
  /** Carries a row of the sidebar to the left, out of the window unless it stops before. */
  const carry = async (what: string, to = -40) => {
    const box = (await ann.channel(what).boundingBox())!;
    const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
    await ann.page.mouse.move(x, y);
    await ann.page.mouse.down();
    for (let i = 1; i <= 8; i++) await ann.page.mouse.move(x + ((to - x) * i) / 8, y + 3 * i);
  };
  const badge = ann.page.getByText("in its own window");

  await ann.channel("general").click();
  const here = ann.page.getByRole("textbox", { name: "Message general" });
  await here.fill("half a thought");

  // A voice channel has no window, and a slip over the edge opens none.
  await carry("Lounge");
  await expect(badge).toBeHidden();
  await ann.page.mouse.up();
  await carry("general", -6);
  await expect(badge).toBeHidden();
  await ann.page.mouse.up();
  await expect(ann.button("Leave call")).toBeHidden();

  // Escape takes it back.
  await carry("general");
  await expect(badge).toBeVisible();
  await ann.page.keyboard.press("Escape");
  await ann.page.mouse.up();
  expect(await windows()).toEqual([]);
  await expect(here).toHaveValue("half a thought");

  // Let go of outside, it has a window, and the main one shows what it did.
  await carry("general");
  await expect(badge).toBeVisible();
  await ann.page.mouse.up();
  const own = await world.chatWindow(ann);
  await expect(own.page.getByRole("textbox", { name: "Message general" })).toHaveValue(
    "half a thought",
  );
  await expect(here).toHaveValue("");
});

test("the header of a chat's window moves and closes it on Windows", async ({ world }) => {
  const bob = await world.person("Bob", { system: "Windows NT 10.0" });
  await world.server(bob);
  await write(bob, "soup is ready");
  const here = bob.page.getByRole("textbox", { name: "Message general" });
  await popOut(bob, "general");

  // There is no window here, so this answers for it.
  const told: string[] = [];
  let maximised = false;
  await bob.page.context().route("**/wails/runtime", async (route) => {
    const { object, method } = route.request().postDataJSON() as { object: number; method: number };
    if (object !== 6 || (method !== 14 && method !== 39)) return route.fallback();
    if (method === 39) told.push((maximised = !maximised) ? "maximised" : "restored");
    await route.fulfill({ json: method === 14 ? maximised : null });
  });
  const { page } = await world.chatWindow(bob);
  const there = page.getByRole("textbox", { name: "Message general" });
  const header = page.locator("header");
  const close = header.getByRole("button", { name: "Close window" });

  // The page draws no title bar there. The header stands in for it, and is at the top.
  await expect(close).toBeVisible();
  await expect(page.getByRole("button", { name: "Minimize" })).toBeHidden();
  await expect(bob.button("Minimize")).toBeVisible();
  expect((await header.boundingBox())!.y).toBeLessThan(12);
  const moves = (part: ReturnType<Page["locator"]>) =>
    part.evaluate((e) => getComputedStyle(e).getPropertyValue("--wails-draggable").trim());
  for (const part of [header, header.getByRole("heading"), header.locator("span").first()])
    expect(await moves(part)).toBe("drag");
  expect(await moves(close)).toBe("no-drag");
  await header.getByRole("heading").dblclick();
  await header.dblclick({ position: { x: 150, y: 8 } });
  await close.dblclick({ trial: true });
  await expect.poll(() => told).toEqual(["maximised", "restored"]);

  // A dialog covers the header, so it brings along what moves and closes the window.
  await there.fill("not sent");
  await page.getByText("soup is ready").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const dialog = page.getByRole("dialog");
  const { x, y } = (await close.boundingBox())!;
  expect(await dialog.getByRole("button", { name: "Close window" }).boundingBox()).toMatchObject({
    x,
    y,
  });
  expect(
    await page.evaluate(() => document.elementFromPoint(100, 30)?.closest("dialog") !== null),
  ).toBe(true);
  await dialog.getByRole("button", { name: "Close window" }).click();
  await expect(here).toHaveValue("not sent");
});

/** Plays a window of Windows 10, which leaves its corners to the page. Here is none. */
async function squareWindow({ page }: Person) {
  const window = { maximised: false };
  const roundCorners = methodOf("RoundCorners");
  await page.context().route("**/wails/runtime", (route) => {
    const { object, method, args } = route.request().postDataJSON() as {
      object: number;
      method: number;
      args?: { methodID?: number };
    };
    if (args?.methodID === roundCorners) return route.fulfill({ json: true });
    if (object === 6 && method === 14) return route.fulfill({ json: window.maximised });
    return route.fallback();
  });
  return window;
}

test("the window has round corners where Windows leaves them square", async ({ world }) => {
  const bob = await world.newcomer("Bob", { system: "Windows NT 10.0" });
  const { page } = bob;
  await expect(bob.button("Skip")).toBeVisible();
  expect(await covers(page)).toEqual([255, 255]);

  const window = await squareWindow(bob);
  await page.reload();
  const isRound = () => expect.poll(() => covers(page)).toEqual([0, 255]);
  await expect(bob.button("Skip")).toBeVisible();
  await isRound();
  await world.setUp(bob);
  await isRound();
  const close = page.getByRole("button", { name: "Close window" });
  await close.hover();
  await isRound();
  await page.setViewportSize({ width: 400, height: 300 });
  await bob.button(/^Show sidebar/).click(); // which goes over all of it
  await expect(bob.button("Close sidebar")).toBeVisible();
  await isRound();
  await page.setViewportSize({ width: 1000, height: 640 });
  await bob.button("Create a server").click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await close.last().hover();
  await isRound();

  window.maximised = true;
  await page.evaluate(() => dispatchEvent(new Event("resize")));
  await expect.poll(() => covers(page)).toEqual([255, 255]);
});

test("a chat's window has round corners where Windows leaves them square", async ({ world }) => {
  const bob = await world.person("Bob", { system: "Windows NT 10.0" });
  await world.server(bob);
  await write(bob, "soup is ready");
  await popOut(bob, "general");
  const window = await squareWindow(bob);
  const { page } = await world.chatWindow(bob);
  const message = page.getByText("soup is ready");
  await expect(message).toBeVisible();
  await expect.poll(() => covers(page)).toEqual([0, 255]);
  await message.click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  expect(await covers(page)).toEqual([0, 255]);

  window.maximised = true;
  await page.evaluate(() => dispatchEvent(new Event("resize")));
  await expect.poll(() => covers(page)).toEqual([255, 255]);
});

test("a server's page shows everyone what the others put there", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  for (const { page } of [ann, bob]) {
    await expect(page.getByRole("heading", { name: "Den", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Members 2" })).toBeVisible();
  }
  await expect(bob.button("Ann Owner")).toBeVisible();
  await expect(bob.button("Edit")).toBeHidden();

  // The server's picture above a chat opens the page, too. A click on its name only folds it.
  await bob.channel("general").click();
  await bob.button("Den's page").last().click();
  for (const folded of [true, false]) {
    await bob.button("Den").click();
    await expect(bob.channel("general")).toBeVisible({ visible: !folded });
    await expect(bob.page.getByRole("heading", { name: "Den", exact: true })).toBeVisible();
  }

  await ann.button("Edit").click();
  const dialog = ann.page.getByRole("dialog");
  await dialog.getByLabel("Choose the icon").setInputFiles(picture);
  await dialog.getByLabel("Choose the background").setInputFiles(picture);
  await dialog.getByRole("textbox", { name: "Name" }).fill("The Den");
  await dialog.getByRole("textbox", { name: "Description" }).fill("Soup on *Sundays*");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(bob.page.getByRole("heading", { name: "The Den", exact: true })).toBeVisible();
  await expect(bob.page.locator("header em")).toHaveText("Sundays");
  const loaded = () =>
    bob.page.locator("header img").evaluateAll((all) => all.map((i) => i.naturalWidth > 0)); // prettier-ignore
  await expect.poll(loaded).toEqual([true, true]);

  await write(bob, "the key is under the pot");
  await ann.channel("general").click();
  await ann.page.getByText("the key is under the pot").click({ button: "right" });
  await ann.page.getByRole("menuitem", { name: "Pin" }).click();
  await bob.openPage("The Den");
  const pinned = bob.button(/^Bob in general the key/);
  await pinned.click();
  await expect(bob.page.getByRole("heading", { name: "general" })).toBeVisible();
  await bob.openPage("The Den");

  await expect(bob.page.getByRole("img", { name: "No plans yet" })).toBeVisible();
  await bob.button("New plan").click();
  await bob.page.getByRole("textbox", { name: "Name" }).fill("Game night");
  await bob.page.getByLabel("Day", { exact: true }).click();
  await bob.page.keyboard.press("ArrowRight"); // from today
  await bob.page.keyboard.press("Enter");
  await bob.page.getByLabel("Time").fill("20:00");
  await bob.choose("Channel", "Lounge");
  await bob.button("Create").click();
  await ann.openPage("The Den");
  await expect(ann.page.getByText(/^Tomorrow at .+, in Lounge$/)).toBeVisible();
  await ann.button("I'm in").click();
  await expect(ann.button("Going")).toBeVisible();
  await expect(bob.page.getByRole("img", { name: "Going: You and Ann" })).toBeVisible();
  // The owner can delete what others made, but not change it.
  await ann.button("Game night options").click();
  await expect(ann.page.getByRole("menuitem")).toHaveText(["Delete plan"]);
  await ann.page.keyboard.press("Escape");
  await bob.button("Game night options").click();
  await bob.page.getByRole("menuitem", { name: "Delete plan" }).click();
  await bob.button("Delete plan").click();
  await expect(ann.page.getByRole("img", { name: "No plans yet" })).toBeVisible();
  await expect(ann.page.getByRole("img", { name: "Nothing pinned yet" })).toBeHidden();
});

test("roles let people do more, for as long as they have them", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  const liv = await world.person("Liv");
  await world.server(ann, bob, liv);
  await write(liv, "buy my book");
  const group = ({ page }: Person, name: string) => page.getByRole("heading", { name });
  const item = ({ page }: Person, name: string) => page.getByRole("menuitem", { name });
  const dialog = ann.page.getByRole("dialog");

  // The owner gives them from the menu of a person.
  for (const person of [ann, bob, liv]) await person.openPage();
  const admin = ann.page.getByRole("menuitemcheckbox", { name: "Admin" });
  // The second click of a double click on a name isn't meant for what the menu has there.
  await ann.button("Bob").evaluate(async (name: HTMLElement) => {
    name.click();
    await new Promise(requestAnimationFrame);
    const second = new MouseEvent("click", { detail: 2, bubbles: true });
    document.querySelector("[role=menuitemcheckbox]")!.dispatchEvent(second);
  });
  await expect(admin).not.toBeChecked();
  await admin.click();
  await expect(admin).toBeChecked();
  for (const person of [ann, bob, liv]) await expect(group(person, "Admin 1")).toBeVisible();
  await ann.page.keyboard.press("Escape");
  await liv.button("Bob").click();
  await expect(liv.page.getByRole("list", { name: "Roles" })).toHaveText("Admin");
  await liv.page.keyboard.press("Escape");
  await expect(liv.button("Edit")).toBeHidden();
  await liv.button("Den").click({ button: "right" });
  await expect(item(liv, "Mute server")).toBeVisible();
  await expect(item(liv, "New channel")).toBeHidden();
  await liv.page.keyboard.press("Escape");

  await bob.button("Edit").click();
  await bob.page.getByRole("textbox", { name: "Description" }).fill("Soup on Sundays");
  await bob.button("Save").click();
  await expect(liv.page.getByText("Soup on Sundays")).toBeVisible();

  await bob.channel("general").click();
  await bob.page.getByText("buy my book").click({ button: "right" });
  await expect(item(bob, "Edit")).toBeHidden();
  await item(bob, "Delete").click();
  await bob.page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
  await liv.channel("general").click();
  await expect(liv.page.getByText("buy my book")).toBeHidden();

  await bob.newChannel();
  await bob.page.getByRole("dialog").getByRole("textbox", { name: "Name" }).fill("news");
  await bob.button("Admin").click();
  await bob.button("Create").click();
  await bob.page.getByRole("textbox", { name: "Message news" }).fill("soup is ready");
  await bob.page.keyboard.press("Enter");
  await liv.channel("news").click();
  await expect(liv.page.getByText("soup is ready")).toBeVisible();
  await expect(liv.page.getByText("Only Admin can write here.")).toBeVisible();
  await expect(liv.page.getByRole("textbox", { name: "Message news" })).toBeHidden();

  // Someone who is about to rename a channel leaves alone what else changes about it meanwhile.
  await ann.channel("general").click({ button: "right" });
  await item(ann, "Edit channel").click();
  await bob.channel("general").click({ button: "right" });
  await item(bob, "Edit channel").click();
  await bob.button("Admin").click();
  await bob.button("Save").click();
  await expect(dialog.getByRole("button", { name: "Admin" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await dialog.getByRole("textbox", { name: "Name" }).fill("lobby");
  await dialog.getByRole("button", { name: "Save" }).click();
  await liv.channel("lobby").click();
  await expect(liv.page.getByText("Only Admin can write here.")).toBeVisible();
  await liv.channel("news").click();

  // What someone did stays when they lose a role.
  await ann.button("Den options").click();
  await item(ann, "Roles").click();
  await dialog.getByRole("button", { name: "Admin 1 person" }).click();
  await dialog.getByRole("button", { name: "Delete role" }).click();
  await expect(dialog.getByText("Then only you can write in lobby and news.")).toBeVisible();
  await dialog.getByRole("button", { name: "Delete role" }).click();
  await expect(dialog.getByText("Drag to change")).toBeHidden();
  for (const person of [bob, liv])
    await expect(person.page.getByText("Only the owner can write here.")).toBeVisible();
  await expect(liv.page.getByText("soup is ready")).toBeVisible();
  await bob.openPage();
  await expect(group(bob, "Members 3")).toBeVisible();
  await expect(bob.page.getByText("Soup on Sundays")).toBeVisible();
  await expect(bob.button("Edit")).toBeHidden();
  await liv.channel("lobby").click();
  await expect(liv.page.getByText("buy my book")).toBeHidden();
});

test("only a Mac asks what Sept may use", async ({ world }) => {
  const bob = await world.newcomer("Bob", { system: "Windows NT 10.0" });
  const { page } = bob;
  await expect(page.getByRole("heading", { name: "Sept" })).toBeFocused();
  await page.keyboard.press("a");
  for (const title of [/key/, /Messages/, /Calls/]) {
    await bob.button("Continue").click();
    await expect(page.getByRole("heading", { name: title })).toBeFocused();
  }
  await bob.button("Continue").click();
  await expect(page.getByPlaceholder("Name")).toBeFocused();
  await bob.button("Back").click(); // at once, while the last step is still leaving
  await expect(page.locator("h1:focus")).toHaveText(/Calls/);
  await bob.button("Continue").click();
  await page.getByPlaceholder("Name").fill("Bob");
  await bob.button("Continue").click();
  await bob.button("Skip").click();
  await expect(page.getByRole("heading", { name: "Hi Bob" })).toBeVisible();

  // Nobody asked, so nobody said no.
  expect(await page.evaluate(() => localStorage.getItem("sept:notifications"))).not.toBe("false");
});

test("the window's buttons work on Windows, also beside a dialog", async ({ world }) => {
  const bob = await world.newcomer("Bob", { system: "Windows NT 10.0" });
  const { page } = bob;
  const names = { 2: "Close", 14: "IsMaximised", 17: "Minimise", 39: "ToggleMaximise" };
  const told: string[] = [];
  let maximised = false;
  // There is no window here, so this answers for it.
  await page.route("**/wails/runtime", async (route) => {
    const { object, method } = route.request().postDataJSON() as { object: number; method: number };
    const name = object === 6 ? names[method as keyof typeof names] : undefined;
    if (!name) return route.fallback();
    if (name === "ToggleMaximise") maximised = !maximised;
    if (name !== "IsMaximised") told.push(name);
    await route.fulfill({ json: name === "IsMaximised" ? maximised : null });
  });
  await bob.button("Skip").click();
  await page.getByPlaceholder("Name").fill("Bob");
  await bob.button("Continue").click();
  await bob.button("Skip").click();

  await bob.button("Create a server").click();
  const dialog = page.getByRole("dialog");
  for (const place of [dialog, page]) {
    await place.getByRole("button", { name: "Minimize" }).click();
    await place.getByRole("button", { name: "Maximize" }).click();
    await page.setViewportSize({ width: 1200, height: 800 });
    await place.getByRole("button", { name: "Restore" }).click();
    await page.setViewportSize({ width: 1000, height: 640 });
    await expect(place.getByRole("button", { name: "Maximize" })).toBeVisible();
    await place.getByRole("button", { name: "Close window" }).click();
    const all = ["Minimise", "ToggleMaximise", "ToggleMaximise", "Close"];
    await expect.poll(() => told).toEqual(all);
    told.length = 0;
    if (place !== dialog) break;
    await expect(dialog).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }
});
