import { expect, test } from "bun:test";
import { dropped, fit, kindOf, sizeLabel } from "../src/lib/files";
import { judge } from "../src/lib/health";

const size = { width: 100, height: 50 };

test("only harmless types are shown", () => {
  expect(kindOf({ type: "image/png", ...size })).toBe("image");
  expect(kindOf({ type: "video/quicktime", ...size })).toBe("video");
  expect(kindOf({ type: "audio/mpeg", width: 0, height: 0 })).toBe("audio");
  for (const type of ["image/svg+xml", "text/html", "application/pdf", "", "IMAGE/PNG"])
    expect(kindOf({ type, ...size })).toBe("file");
  expect(kindOf({ type: "image/png", width: 0, height: 0 })).toBe("file");
});

test("sizes are readable", () => {
  expect([999, 1500, 999_600, 8 << 20].map(sizeLabel)).toEqual([
    "999 B",
    "2 KB",
    "1.0 MB",
    "8.4 MB",
  ]);
  expect(fit(4000, 3000, 400, 320)).toEqual({ width: 400, height: 300 });
  expect(fit(20, 10, 400, 320)).toEqual({ width: 20, height: 10 });
});

test("a dropped folder has nothing to send", () => {
  const item = (file: File | null, isDirectory = false) => ({
    getAsFile: () => file,
    webkitGetAsEntry: () => file && { isDirectory },
  });
  const note = new File(["hello"], "note.txt");
  const folder = new File(["what Chromium makes up"], "photos");
  const items = [item(folder, true), item(null), item(note)];
  const files = dropped({ items } as unknown as DataTransfer);
  expect(files.map((f) => f.size)).toEqual([0, 5]);
  expect(files[1]).toBe(note);
});

test("a connection is judged by its worst part", () => {
  const fine = { rtt: 20, up: 0, down: 0, loss: 0, held: "" } as const;
  expect(judge(fine)).toMatchObject({ level: "good", advice: "" });
  expect(judge({ ...fine, rtt: 180 }).level).toBe("fair");
  expect(judge({ ...fine, loss: 20 })).toMatchObject({
    level: "poor",
    delay: "good",
    lost: "poor",
  });
  expect(judge({ ...fine, held: "upload" })).toMatchObject({
    level: "fair",
    delay: "good",
    lost: "good",
  });
  expect(judge({ ...fine, held: "upload" }).advice).toContain("upload");
});
