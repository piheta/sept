import type { Page } from "@playwright/test";
import { expect, test, type Person } from "./world";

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
  await world.server(ann, bob);
  await ann.button("Add a server").click();
  await ann.page.getByRole("textbox", { name: "Name" }).fill("Shed");
  await ann.button("Create").click();
  const link = ann.page.getByText(/^sept:/);
  const first = (await link.textContent())!.trim();
  await ann.page.keyboard.press("Escape");
  await ann.button("Shed options").click();
  await ann.page.getByRole("menuitem", { name: "Invite people" }).click();
  await ann.button("Stop earlier invites").click();
  await expect(ann.page.getByText("Earlier invites stopped")).toBeVisible();
  await expect(ann.button("Stop earlier invites")).toBeHidden();
  const invite = (await link.textContent())!.trim();
  await accept(bob, first);
  await expect(bob.page.getByRole("alert")).toHaveText(/^This invite doesn't work any more/);
  await bob.page.keyboard.press("Escape");

  await ann.page.keyboard.press("Escape");
  await ann.button("Shed options").click();
  await ann.page.getByRole("menuitem", { name: "Reset invites" }).click();
  await ann.button("Reset").click();
  await expect(ann.page.getByText("Old ones don't work any more.")).toBeVisible();

  await accept(bob, invite);
  const notice = bob.page.getByRole("heading", { name: "You need a new invite to Shed" });
  await expect(notice).toBeVisible();
  await bob.channel("general").click();
  await expect(notice).toBeHidden();
  await bob.button(/^Shed You aren't in it/).click();
  await expect(notice).toBeVisible();
  await bob.button("Remove from sidebar").click();
  await expect(bob.button("Shed options")).toBeHidden();
  await expect(bob.page.getByRole("heading", { name: "general" })).toBeVisible();
});

test("someone who set Sept up twice is removed as both, and stays out", async ({ world }) => {
  const [ann, liv] = [await world.person("Ann"), await world.person("Liv")];
  const laptop = await world.newcomer("Liv's laptop");
  await laptop.button("Skip").click();
  await laptop.page.getByPlaceholder("Name").fill("Liv");
  await laptop.button("Continue").click();
  await laptop.button("Skip").click();
  await world.server(ann, liv, laptop);
  await ann.channel("general").click();
  await ann.page.getByRole("textbox", { name: "Message general" }).fill("soup at six");
  await ann.page.keyboard.press("Enter");
  for (const person of [liv, laptop]) {
    await person.channel("general").click();
    await expect(person.page.getByText("soup at six")).toBeVisible();
  }

  const dialog = (name: string) => ann.page.getByRole("dialog", { name });
  const choose = async (name: string) => {
    await ann.button("Den options").click();
    await ann.page.getByRole("menuitem", { name }).click();
  };
  await choose("Members");
  await expect(dialog("Members of Den").getByRole("listitem")).toHaveCount(3);
  const question = dialog("Remove Liv from Den?");
  const remove = question.getByRole("button", { name: "Remove" });
  // The second click of a double click on the list can land on the question's button, which
  // has the focus, and isn't an answer. A quick one after that is.
  await ann
    .button("Remove: Liv")
    .first()
    .evaluate(async (button: HTMLElement) => {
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
  await ann.page.keyboard.press("Escape");
  const invite = async () => {
    await choose("Invite people");
    const text = await dialog("Invite people to Den")
      .getByText(/^sept:/)
      .textContent();
    await ann.page.keyboard.press("Escape");
    return text!.trim();
  };
  await accept(liv, await invite());
  await expect(liv.page.getByRole("alert")).toHaveText("The owner removed you from this server");
  await choose("Reset invites");
  await ann.button("Reset").click();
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
  await bob.button("Den options").click();
  await bob.page.getByRole("menuitem", { name: "Invite people" }).click();
  await accept(laptop, (await bob.page.getByText(/^sept:/).textContent())!);
  await bob.page.keyboard.press("Escape");
  await write(laptop, "still me", "Bob"); // before their chat is back
  await expect(laptop.page.getByText("yes please")).toBeVisible();
  await expect(bob.page.getByText("still me")).toBeVisible();
  await laptop.button("Remove them").click();
  await dialog.getByRole("button", { name: "Remove" }).click();
  await expect(ann.page.getByRole("heading", { name: "This device was removed" })).toBeVisible();
  await write(laptop, "back again");
  await expect(laptop.page.getByText("where are you?")).toBeVisible();
  await bob.channel("general").click();
  await expect(bob.page.getByText("back again")).toBeVisible();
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
