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
  const invite = (await ann.page.getByText(/^sept:/).textContent())!.trim();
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

test("someone with two computers is removed from both, and let back in", async ({ world }) => {
  const [ann, liv] = [await world.person("Ann"), await world.person("Liv")];
  const laptop = await world.newcomer("Liv's laptop");
  await laptop.button("Skip").click();
  await laptop.page.getByPlaceholder("Name").fill("Liv");
  await laptop.button("Continue").click();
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
  await ann.button("Remove: Liv").first().click();
  const question = dialog("Remove Liv from Den?");
  const remove = question.getByRole("button", { name: "Remove" });
  // The second click of a double click on the list can land here, and isn't an answer.
  await remove.dispatchEvent("click", { detail: 2 });
  await question.getByText("Also remove the other Liv").click();
  await remove.click();
  for (const { page } of [liv, laptop]) {
    await expect(page.getByRole("heading", { name: "You were removed from Den" })).toBeVisible();
    await expect(page.getByText("soup at six")).toBeHidden();
  }

  await ann.page.keyboard.press("Escape");
  await choose("Reset invites"); // which lets nobody back in
  await ann.button("Reset").click();
  await choose("Members");
  await ann.button("Let back in: Liv").first().click();
  await expect(dialog("Invite Liv to Den")).toBeVisible();
  await ann.page.keyboard.press("Escape");
  await choose("Members");
  await ann.button("Let back in: Liv").click();
  // It is the newest one, so it works for both.
  const invite = await dialog("Invite Liv to Den")
    .getByText(/^sept:/)
    .textContent();
  for (const person of [liv, laptop]) {
    await accept(person, invite!.trim());
    await expect(person.page.getByText("soup at six")).toBeVisible();
  }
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
  await expect(page.getByRole("heading", { name: "Hi Bob" })).toBeVisible();

  // Nobody asked, so nobody said no.
  expect(await page.evaluate(() => localStorage.getItem("sept:notifications"))).not.toBe("false");
});
