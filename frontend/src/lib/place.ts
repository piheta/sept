/** Photos that some systems have no type for. */
const PHOTOS = /\.(hei[cf]|dng|tiff?)$/i;

/** The bytes that one value of each type takes up in Exif. */
const SIZES = [0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8];

/** The type of a box in a video that players skip. */
const FREE = new TextEncoder().encode("free");

/**
 * Removes where a photo or video was taken, which phones add by themselves. That is blanked
 * where it stands, so nothing moves, and the rest stays as good as it was. It doesn't look for
 * names of places, which some programs add as text.
 */
export async function withoutPlace(file: File): Promise<File> {
  const photo = file.type.startsWith("image/") || PHOTOS.test(file.name);
  if (!photo && !file.type.startsWith("video/")) return file;
  const [start, end] = photo ? [0, file.size] : await about(file);
  const bytes = new Uint8Array(await file.slice(start, end).arrayBuffer());
  if (!blank(bytes)) return file;
  return new File([file.slice(0, start), bytes, file.slice(end)], file.name, { type: file.type });
}

/** Where a video says things about itself, apart from its pictures and sound. */
async function about(file: File): Promise<[number, number]> {
  for (let start = 0; start + 8 <= file.size;) {
    const head = new DataView(await file.slice(start, start + 16).arrayBuffer());
    let size = head.getUint32(0);
    if (size === 1 && head.byteLength === 16) size = Number(head.getBigUint64(8));
    const end = size ? start + size : file.size;
    if (head.getUint32(4) === 0x6d6f6f76) return [start, end]; // "moov"
    if (end < start + 8) break; // not a box
    start = end;
  }
  return [0, 0];
}

/** Tells whether there was anything to blank. */
function blank(bytes: Uint8Array<ArrayBuffer>): boolean {
  const text = new TextDecoder("latin1").decode(bytes); // a character for each byte
  let found = false;
  // Exif, also that of the small pictures inside a photo.
  for (const { index } of text.matchAll(/II\*\0|MM\0\*/g)) {
    try {
      found = blankExif(bytes, index) || found;
    } catch (err) {
      if (!(err instanceof RangeError)) throw err; // or it's no Exif, or damaged
    }
  }
  // The same in XMP, and in videos, such as +59.9139+010.7522+012.000/
  const xmp = /exif:GPS\w+\s*=\s*(["'])[^"'<]*\1|<(exif:GPS\w+)>[^<]*<\/\2>/g;
  const video = /[+-]\d{2,6}\.\d+[+-]\d{3,7}\.\d+([+-]\d+(\.\d+)?)?(CRS\w+)?\//g;
  for (const pattern of [xmp, video]) {
    for (const { index, 0: place } of text.matchAll(pattern)) {
      bytes.fill(0x20, index, index + place.length);
      found = true;
    }
  }
  // Some videos have it as numbers, in a box of its own. This makes that an empty one.
  for (const { index } of text.matchAll(/(?<=[^]{4})loci\0{4}/g)) {
    const size = new DataView(bytes.buffer).getUint32(index - 4);
    bytes.fill(0, index, index - 4 + size).set(FREE, index);
    found = true;
  }
  if (found && text.startsWith("PNG", 1)) checkAgain(bytes);
  return found;
}

function blankExif(bytes: Uint8Array<ArrayBuffer>, start: number): boolean {
  const view = new DataView(bytes.buffer, start);
  const little = bytes[start] === 0x49;
  const short = (at: number) => view.getUint16(at, little);
  const long = (at: number) => view.getUint32(at, little);
  const entries = (list: number) =>
    Array.from({ length: short(list) }, (_, i) => list + 2 + i * 12);

  const gps = entries(long(4)).find((at) => short(at) === 0x8825 && long(at + 4) === 1);
  if (gps === undefined) return false;
  const list = long(gps + 8);
  const all = entries(list);
  // Some programs leave this pointing at something else.
  if (!all.length || all.some((at) => short(at) > 31 || !SIZES[short(at + 2)])) return false;
  for (const at of all) {
    const size = SIZES[short(at + 2)] * long(at + 4);
    const value = start + long(at + 8);
    if (size > 4) bytes.fill(0, value, value + size);
  }
  bytes.fill(0, start + list, start + list + 2 + all.length * 12);
  return true;
}

/** Each part of a PNG ends with a checksum, and parts with a wrong one count as damaged. */
function checkAgain(bytes: Uint8Array<ArrayBuffer>) {
  const view = new DataView(bytes.buffer);
  for (let at = 8; at + 12 <= bytes.length;) {
    const end = at + 8 + view.getUint32(at);
    const type = view.getUint32(at + 4);
    if ((type === 0x65584966 || type === 0x69545874) && end + 4 <= bytes.length) {
      let sum = -1; // of "eXIf" and "iTXt", which can say where it was
      for (const byte of bytes.subarray(at + 4, end)) {
        sum ^= byte;
        for (let i = 0; i < 8; i++) sum = (sum >>> 1) ^ (sum & 1 ? 0xedb88320 : 0);
      }
      view.setInt32(end, ~sum);
    }
    at = end + 4;
  }
}
