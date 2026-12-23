import type { Page } from "@playwright/test";
import { expect, test } from "./world";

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
