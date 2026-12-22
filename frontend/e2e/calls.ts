import { expect, test } from "./world";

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

test("a screen can be watched, stopped and shared again", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  for (let i = 0; i < 2; i++) {
    await ann.share();
    await bob.button("Watch").click();
    await bob.sees(screen);
    await ann.stopSharing();
    await expect(screen).toBeHidden();
  }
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

test("a call comes back after the node was away", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  await ann.share();
  await bob.button("Watch").click();
  const screen = bob.page.getByLabel("Ann's screen", { exact: true });
  await bob.sees(screen);

  await world.stopNode();
  await expect(bob.page.getByText("Reconnecting").first()).toBeVisible();
  await world.startNode();
  for (const person of [ann, bob])
    await expect.poll(() => person.hearing(), { timeout: 45_000 }).toBe(1);
  await bob.sees(screen);
});

test("a call goes over TCP when a network blocks UDP", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann", { udp: false }), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.join();
  await bob.join();
  for (const person of [ann, bob]) await expect.poll(() => person.hearing()).toBe(1);
  expect(await ann.ways()).toEqual(["tcp"]);
  await ann.share();
  await bob.button("Watch").click();
  await bob.sees(bob.page.getByLabel("Ann's screen", { exact: true }));
});

test("sounds tell what happens in a call", async ({ world }) => {
  const [ann, bob] = [await world.person("Ann"), await world.person("Bob")];
  await world.server(ann, bob);
  await ann.newVoiceChannel("Office");
  await expect(bob.channel("Office")).toBeVisible();

  await ann.join();
  expect(await ann.heard()).toEqual([]);
  await bob.join();
  expect(await ann.heard()).toEqual(["join"]);
  await ann.share();
  expect(await bob.heard()).toEqual(["live"]);
  await ann.stopSharing();
  await bob.join("Office"); // straight from one call to the other
  expect(await bob.heard()).toEqual([]);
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
  await ann.button("Watch").click();
  await ann.sees(screen);
  for (const person of [bob, cat]) await expect.poll(() => person.hearing()).toBe(2);

  await ann.leave();
  await ann.join("Lounge");
  await ann.sees(ann.tile("Cat").locator("video"));
  await expect(screen).toBeHidden(); // also when we watched it before
});
