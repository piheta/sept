import { expect, test } from "bun:test";
import { withoutPlace } from "../src/lib/place";

const ascii = (text: string) => [...text].map((c) => c.charCodeAt(0));

/** Exif as a phone writes it: turned to the side, and taken at 59° 54' N. */
function exif(little: boolean, offset = 0) {
  const view = new DataView(new ArrayBuffer(8 + 30 + 30 + 24));
  let at = 0;
  const short = (n: number) => view.setUint16((at += 2) - 2, n, little);
  const long = (n: number) => view.setUint32((at += 4) - 4, n, little);
  const entry = (tag: number, type: number, count: number) => (
    short(tag),
    short(type),
    long(count)
  );
  view.setUint16(0, little ? 0x4949 : 0x4d4d);
  at = 2;
  (short(42), long(8), short(2));
  (entry(0x0112, 3, 1), short(6), short(0));
  (entry(0x8825, 4, 1), long(38 + offset), long(0));
  short(2);
  (entry(1, 2, 2), view.setUint8(at, 78), (at += 4)); // "N"
  (entry(2, 5, 3), long(68), long(7));
  for (const n of [59, 1, 54, 1, 0, 1]) long(n);
  return [...new Uint8Array(view.buffer)];
}

async function clean(name: string, type: string, before: number[]) {
  const file = await withoutPlace(new File([new Uint8Array(before)], name, { type }));
  expect(file).toMatchObject({ name, type, size: before.length });
  const after = [...new Uint8Array(await file.arrayBuffer())];
  return { file, after, text: String.fromCharCode(...after) };
}

test("a photo forgets where it was taken, and nothing else", async () => {
  for (const little of [true, false]) {
    const tiff = exif(little);
    const start = ascii("\xff\xd8Exif\0\0");
    const end = ascii("the picture");
    for (const [name, type] of [
      ["a.jpg", "image/jpeg"],
      ["a.heic", ""],
    ]) {
      const { after } = await clean(name, type, [...start, ...tiff, ...end]);
      const kept = tiff.map((byte, i) => (i < 38 || (i >= 64 && i < 68) ? byte : 0));
      expect(after).toEqual([...start, ...kept, ...end]);
    }
  }
});

test("damaged photos stay as they are", async () => {
  const whole = exif(true);
  const elsewhere = exif(true, -30); // says that the first list is the one with the place
  for (const photo of [whole.slice(0, 40), whole.slice(0, 6), elsewhere])
    expect((await clean("a.jpg", "image/jpeg", photo)).after).toEqual(photo);
});

test("XMP forgets it as well", async () => {
  const xmp = (a: string, b: string) =>
    `<rdf:Description ${a} tiff:Orientation="6"><dc:title>Oslo</dc:title>${b}</rdf:Description>`;
  const [a, b] = [`exif:GPSLatitude="59,54.8N"`, "<exif:GPSLongitude>10,45E</exif:GPSLongitude>"];
  const { text } = await clean("a.webp", "image/webp", ascii(xmp(a, b)));
  expect(text).toBe(xmp(" ".repeat(a.length), " ".repeat(b.length)));
});

test("a PNG stays valid", async () => {
  const part = (type: string, data: number[]) => {
    const all = new Uint8Array([0, 0, 0, data.length, ...ascii(type), ...data, 0, 0, 0, 0]);
    new DataView(all.buffer).setUint32(8 + data.length, Bun.hash.crc32(all.slice(4, -4)));
    return [...all];
  };
  const png = [...ascii("\x89PNG\r\n\x1a\n"), ...part("eXIf", exif(false)), ...part("IEND", [])];
  const { after } = await clean("a.png", "image/png", png);
  expect(after).not.toEqual(png);
  expect(after).toEqual([
    ...png.slice(0, 8),
    ...part("eXIf", after.slice(16, 16 + exif(false).length)),
    ...part("IEND", []),
  ]);
});

test("a video forgets it, but only where it speaks about itself", async () => {
  const box = (type: string, data: number[]) => [0, 0, 0, 8 + data.length, ...ascii(type), ...data];
  const place = "+59.9139+010.7522+012.300/";
  const video = (about: number[]) => [
    ...box("ftyp", ascii("qt  ")),
    ...box("mdat", ascii(place)),
    ...box("moov", about),
  ];
  const numbers = [0, 0, 0, 0, 0x15, 0xc7, 0, 0, 0, 59, 0xe9, 0xf5];
  const { after } = await clean(
    "a.mov",
    "video/quicktime",
    video([...box("name", ascii(place)), ...box("loci", numbers), ...box("trak", [1, 2])]),
  );
  expect(after).toEqual(
    video([
      ...box("name", ascii(" ".repeat(place.length))),
      ...box("free", numbers.fill(0)),
      ...box("trak", [1, 2]),
    ]),
  );
});

test("other files go as they are", async () => {
  const text = [...ascii('\0\0\0\x20moovexif:GPSLatitude="59.91"'), ...exif(true)];
  for (const type of ["text/plain", "application/zip", "audio/mp4", ""]) {
    const file = new File([new Uint8Array(text)], "a.bin", { type });
    expect(await withoutPlace(file)).toBe(file);
  }
  const plain = new File(["no place in here"], "a.png", { type: "image/png" });
  expect(await withoutPlace(plain)).toBe(plain);
});
