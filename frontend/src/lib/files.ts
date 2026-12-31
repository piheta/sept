import type { SharedFile } from "./types";

/** The same limits as in Go, which has the final say. */
export const MAX_FILES = 10;
export const MAX_SIZE = 100 << 20;

/** Pictures and videos up to this size load by themselves once they are in view. */
export const AUTO_LOAD = 8 << 20;

/**
 * How many pixels a picture or a video may have to load by itself, and once someone clicks on it. Each
 * takes about five bytes of memory, and three times as much in a video.
 */
export const PIXELS = {
  image: { alone: 25e6, most: 120e6, weight: 1 },
  video: { alone: 9e6, most: 36e6, weight: 3 },
};

/** Something on the page, and whether it has to stay as it's in view. */
export interface Loaded {
  inView: boolean;
  load(): void;
  unload(): void;
}

/** What is on the page can only take so much in all. What is out of view makes room for more. */
export class Room {
  #taken = new Map<Loaded, number>();
  /** What there was no room for. */
  #waiting = new Set<Loaded>();

  constructor(readonly most: number) {}

  take(one: Loaded, pixels: number): boolean {
    this.leave(one);
    let left = this.most - pixels;
    for (const taken of this.#taken.values()) left -= taken;
    for (const [other, taken] of this.#taken) {
      if (left >= 0) break;
      if (other.inView) continue;
      this.#taken.delete(other);
      other.unload();
      left += taken;
    }
    if (left >= 0) this.#taken.set(one, pixels);
    else this.#waiting.add(one);
    return left >= 0;
  }

  leave(one: Loaded) {
    this.#taken.delete(one);
    this.#waiting.delete(one);
  }

  /** Something came into view or went out of it, which makes room for what waits in there. */
  move(one: Loaded, inView: boolean) {
    one.inView = inView;
    if (!inView) for (const other of [...this.#waiting]) if (other.inView) other.load();
  }
}

/** For the pixels of what loaded by itself. This is ten photos of a phone. */
export const room = new Room(125e6);

// Only what cannot run anything, and what both WebKit and Chromium can show.
const IMAGES = ["png", "jpeg", "gif", "webp", "avif", "bmp"].map((t) => `image/${t}`);
const VIDEOS = ["mp4", "webm", "quicktime"].map((t) => `video/${t}`);
const SOUNDS = ["mpeg", "mp4", "x-m4a", "aac", "wav", "x-wav", "ogg", "webm", "flac"].map(
  (t) => `audio/${t}`,
);

export type FileKind = "image" | "video" | "audio" | "file";

export function kindOf({
  type,
  width,
  height,
}: Omit<SharedFile, "id" | "name" | "size">): FileKind {
  if (SOUNDS.includes(type)) return "audio";
  if (!width || !height) return "file";
  return IMAGES.includes(type) ? "image" : VIDEOS.includes(type) ? "video" : "file";
}

export function sizeLabel(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`;
  if (bytes < 999_500) return `${Math.round(bytes / 1000)} KB`;
  return `${(bytes / 1_000_000).toFixed(1)} MB`;
}

/** Scales a picture down, never up, to fit a box. */
export function fit(width: number, height: number, maxWidth: number, maxHeight: number) {
  const scale = Math.min(1, maxWidth / width, maxHeight / height);
  return { width: Math.round(width * scale), height: Math.round(height * scale) };
}

/** The size of a picture or video, or zeros for anything this web view can't show. */
export async function measure(file: File): Promise<{ width: number; height: number }> {
  const none = { width: 0, height: 0 };
  const url = URL.createObjectURL(file);
  try {
    if (IMAGES.includes(file.type)) {
      const image = new Image();
      image.src = url;
      await image.decode();
      return { width: image.naturalWidth, height: image.naturalHeight };
    }
    if (VIDEOS.includes(file.type)) {
      const video = Object.assign(document.createElement("video"), {
        preload: "metadata",
        muted: true,
      });
      await new Promise((resolve, reject) => {
        video.onloadedmetadata = resolve;
        video.onerror = reject;
        setTimeout(reject, 5000);
        video.src = url;
      });
      const size = { width: video.videoWidth, height: video.videoHeight };
      video.removeAttribute("src");
      video.load();
      return size;
    }
  } catch {
    // Damaged, or a format this system doesn't know. It can still be sent as a file.
  } finally {
    URL.revokeObjectURL(url);
  }
  return none;
}

export const hasFiles = (data: DataTransfer | null) => !!data?.types.includes("Files");

/**
 * The files of a drop. A folder comes as an empty file: Chromium gives it a size, but
 * nothing in it can be read.
 */
export function dropped({ items }: DataTransfer): File[] {
  return [...items].flatMap((item) => {
    const file = item.getAsFile();
    if (!file) return [];
    return item.webkitGetAsEntry()?.isDirectory ? new File([], file.name) : file;
  });
}
