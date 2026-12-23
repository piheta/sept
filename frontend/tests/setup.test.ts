import { afterEach, expect, mock, test } from "bun:test";

// Svelte's compiler isn't here to replace this.
Object.assign(globalThis, {
  $state: Object.assign(<T>(value: T) => value, { raw: <T>(value: T) => value }),
});
let asked = 0;
let allowed = false;
mock.module("../src/lib/services", () => ({
  backend: {
    allowNotifications: async () => (asked++, (allowed = true)),
    desktopStatus: async () => ({ notifies: allowed }),
  },
}));
const { Device } = await import("../src/components/setup/device.svelte");
const { Desktop } = await import("../src/lib/desktop.svelte");

/** A microphone or camera that opens once `answer` is called, or doesn't. */
function system() {
  const tracks = [{ on: true, stop: () => void (tracks[0].on = false) }];
  let answer!: (error?: string) => void;
  let questions = 0;
  const getUserMedia = () => {
    questions++;
    return new Promise((resolve, reject) => {
      answer = (error) =>
        error
          ? reject(Object.assign(new Error(), { name: error }))
          : resolve({ getTracks: () => tracks });
    });
  };
  Object.assign(navigator, { mediaDevices: { getUserMedia }, permissions: undefined });
  return {
    answer: (error?: string) => answer(error),
    on: () => tracks[0].on,
    questions: () => questions,
  };
}

Object.assign(globalThis, {
  AudioContext: class {
    createMediaStreamSource = () => ({ connect() {} });
    close = async () => {};
  },
  AnalyserNode: class {
    getByteTimeDomainData = (samples: Uint8Array) => samples.fill(255);
  },
});

afterEach(() => {
  asked = 0;
  allowed = false;
});

test("a microphone is on until someone leaves", async () => {
  const { answer, on } = system();
  const mic = new Device("microphone");
  await mic.enter(true);
  const done = mic.ask();
  answer();
  await done;
  expect([mic.state, mic.live, on()]).toEqual(["yes", true, true]);
  expect(mic.level()).toBeGreaterThan(0.5);
  mic.leave();
  expect([mic.state, mic.live, on(), mic.level()]).toEqual(["yes", false, false, 0]);
});

test("a camera is off again at once, and so is a microphone that nobody watches", async () => {
  for (const kind of ["camera", "microphone"] as const) {
    const { answer, on } = system();
    const device = new Device(kind);
    await device.enter(kind === "camera");
    const done = device.ask();
    if (kind === "microphone") device.leave();
    answer();
    await done;
    expect([device.state, device.live, on()]).toEqual(["yes", false, false]);
  }
});

test("what was answered isn't asked again", async () => {
  const { answer, questions } = system();
  const camera = new Device("camera");
  const done = camera.ask();
  void camera.ask();
  answer();
  await done;
  await camera.ask();
  expect(questions()).toBe(1);
});

test("a no isn't the same as having none", async () => {
  for (const [error, state] of [
    ["NotAllowedError", "no"],
    ["NotFoundError", "missing"],
    ["NotReadableError", "stuck"],
  ] as const) {
    const { answer } = system();
    const mic = new Device("microphone");
    const done = mic.ask();
    answer(error);
    await done;
    expect(mic.state).toBe(state);
  }
});

test("people who had a name are asked for notifications once", async () => {
  const desktop = new Desktop();
  await desktop.meet();
  await desktop.meet();
  expect(asked).toBe(1);
});

test("new people who were asked aren't asked again", async () => {
  const desktop = new Desktop();
  await desktop.refresh();
  await desktop.ask();
  desktop.settle();
  await desktop.meet();
  expect([asked, desktop.wanted]).toEqual([1, true]);
});

test("new people who skipped it are only asked once they turn it on", async () => {
  const desktop = new Desktop();
  await desktop.refresh();
  desktop.settle();
  await desktop.meet();
  expect([asked, desktop.wanted]).toEqual([0, false]);
  desktop.want(true);
  await desktop.meet();
  expect(asked).toBe(1);
});

test("where a system doesn't ask, nothing has to be decided", async () => {
  allowed = true;
  const desktop = new Desktop();
  await desktop.refresh();
  desktop.settle();
  expect(desktop.wanted).toBe(true);
});
