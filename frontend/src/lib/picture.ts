/** The same limit as in Go. */
const MAX_BYTES = 45 << 10;

/** Pictures of people and servers, in pixels: twice or three times the size they are shown at. */
export const sizes = {
  picture: { width: 256, height: 256 },
  background: { width: 864, height: 288 },
  /** Behind the top of a server's page, which can be a lot wider than high. */
  banner: { width: 1400, height: 350 },
};

/** The middle part of a picture that has the same shape as a box. */
export function middle(from: { width: number; height: number }, to: typeof from) {
  const scale = Math.min(from.width / to.width, from.height / to.height);
  const width = to.width * scale;
  const height = to.height * scale;
  return { x: (from.width - width) / 2, y: (from.height - height) / 2, width, height };
}

async function open(url: string): Promise<HTMLImageElement> {
  const image = new Image();
  image.src = url;
  await image.decode().catch(() => {
    throw new Error("this file can't be shown as a picture");
  });
  return image;
}

/** Makes a PNG of any picture this system can show. Of a GIF, that's the first frame. */
export async function toPng(url: string): Promise<Blob> {
  const image = await open(url);
  const canvas = document.createElement("canvas");
  canvas.width = image.naturalWidth;
  canvas.height = image.naturalHeight;
  canvas.getContext("2d")?.drawImage(image, 0, 0);
  const png = await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/png"));
  if (!png) throw new Error("the picture is too large");
  return png;
}

/**
 * Makes a small JPEG of any picture this system can show. Drawing it again also
 * leaves out what cameras add, such as where it was taken.
 */
export async function shrink(file: File, size: { width: number; height: number }): Promise<Blob> {
  const url = URL.createObjectURL(file);
  try {
    const image = await open(url);
    const canvas = Object.assign(document.createElement("canvas"), size);
    const context = canvas.getContext("2d")!;
    context.fillStyle = "#131b2a"; // behind see-through parts, since JPEGs have none
    context.fillRect(0, 0, size.width, size.height);
    context.imageSmoothingQuality = "high";
    // Drawings can come without a size of their own.
    const from = { width: image.naturalWidth || 512, height: image.naturalHeight || 512 };
    const part = middle(from, size);
    context.drawImage(
      image,
      ...([part.x, part.y, part.width, part.height] as const),
      ...([0, 0, size.width, size.height] as const),
    );
    for (let quality = 0.9; quality > 0.1; quality -= 0.1) {
      const jpeg = await new Promise<Blob | null>((done) =>
        canvas.toBlob(done, "image/jpeg", quality),
      );
      if (jpeg && jpeg.size <= MAX_BYTES) return jpeg;
    }
    throw new Error("the picture has too much detail");
  } finally {
    URL.revokeObjectURL(url);
  }
}
