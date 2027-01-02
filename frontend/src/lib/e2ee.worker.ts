/**
 * Encrypts every audio and video frame on its way to the others, and decrypts
 * theirs, so that the node can forward calls without being able to follow them.
 * Frames without a valid key are dropped, never passed through.
 *
 * Frame layout: clear header | AES-GCM ciphertext and tag | counter (4) | header size (1)
 */

export interface TransformOptions {
  op: "encrypt" | "decrypt";
  /** Which key to use, see `keyName` in call.svelte.ts. */
  key: string;
  /** Tells which key comes next. */
  next: MessagePort;
}

export interface KeyMessage {
  name: string;
  /**
   * The raw key, or null to forget it. Not a CryptoKey: to copy one, WebKit needs
   * a master key from the keychain, and asks for a password after every update.
   */
  key: ArrayBuffer | null;
}

interface Frame {
  data: ArrayBuffer;
  /** Only pictures have one. */
  type?: "key" | "delta" | "empty";
  getMetadata(): { rtpTimestamp?: number };
  /** The same for sound. Safari only has this one before version 26. */
  timestamp: number;
}

interface Transformer {
  options: TransformOptions;
  readable: ReadableStream<Frame>;
  writable: WritableStream<Frame>;
}

const TRAILER = 5;

/** The number of Opus, which the node gives it. */
const OPUS = 111;
/**
 * How many packets later a copy of each sound travels. That many may get lost in a row. The node
 * goes by it, too: see `copies` in internal/sfu/ears.go.
 */
const LATER = 3;

/** How far out of order frames may arrive, and how many we remember having seen. */
const WINDOW = 2048;

interface Key {
  key: Promise<CryptoKey>;
  /** The counter for the next frame we encrypt. */
  next: number;
  newest: number;
  /** The counters of recent frames plus one, each at its remainder by WINDOW. */
  seen: Uint32Array;
}

const keys = new Map<string, Key>();
let awake: ReturnType<typeof setInterval> | undefined;

self.onmessage = ({ data: { name, key } }: MessageEvent<KeyMessage>) => {
  if (!key) keys.delete(name);
  else
    keys.set(name, {
      key: crypto.subtle.importKey("raw", key, "AES-GCM", false, ["encrypt", "decrypt"]),
      next: 0,
      newest: 0,
      seen: new Uint32Array(WINDOW),
    });
  // In WebKit, a worker that has nothing to do about 45 seconds after it began, such as while we are deafened,
  // takes a second to wake up, and the first voice waits for that. So this one never rests during a call.
  clearInterval(awake);
  if (keys.size) awake = setInterval(() => {}, 1000);
};

// WebRTC's VP8 and VP9 code peeks at the start of a frame to tell keyframes
// apart, so those bytes stay readable. They are still authenticated.
function headerSize(frame: Frame): number {
  if (frame.type === undefined) return 0;
  return Math.min(frame.type === "key" ? 10 : 3, frame.data.byteLength);
}

function nonce(counter: number): Uint8Array<ArrayBuffer> {
  const iv = new Uint8Array(12);
  new DataView(iv.buffer).setUint32(8, counter);
  return iv;
}

interface Sound {
  data: Uint8Array;
  at: number;
}

/**
 * Adds the sound from three packets before, so that who missed it still gets it in time. Browsers
 * take this apart by themselves: it's RED, see RFC 2198.
 */
function withCopy(frame: Frame, sent: Sound[]): Uint8Array<ArrayBuffer> {
  const at = frame.getMetadata().rtpTimestamp ?? frame.timestamp;
  const data = new Uint8Array(frame.data);
  const copy = sent.length === LATER ? sent.shift()! : { data: new Uint8Array(0), at };
  sent.push({ data, at });
  const back = (at - copy.at) >>> 0;
  const size = copy.data.length;
  if (!size || size >= 1 << 10 || back >= 1 << 14) return Uint8Array.of(OPUS, ...data);
  const red = new Uint8Array(5 + size + data.length);
  new DataView(red.buffer).setUint32(0, ((0x80 | OPUS) << 24) | (back << 10) | size);
  red[4] = OPUS;
  red.set(copy.data, 5);
  red.set(data, 5 + size);
  return red;
}

// A share can get another line to the node, and with it another encryptor. The counter
// belongs to the key, so no nonce is used twice.
function encryptor(options: TransformOptions) {
  const sent: Sound[] = [];
  return async (frame: Frame, out: TransformStreamDefaultController<Frame>) => {
    const state = keys.get(options.key);
    const key = await state?.key;
    if (!state || !key || state.next === 0xffffffff) return;
    const n = state.next++;
    const plain = frame.type ? new Uint8Array(frame.data) : withCopy(frame, sent);
    const header = headerSize(frame);
    const clear = plain.subarray(0, header);
    const sealed = await crypto.subtle.encrypt(
      { name: "AES-GCM", iv: nonce(n), additionalData: clear },
      key,
      plain.subarray(header),
    );
    const data = new Uint8Array(header + sealed.byteLength + TRAILER);
    data.set(clear);
    data.set(new Uint8Array(sealed), header);
    const trailer = new DataView(data.buffer, header + sealed.byteLength);
    trailer.setUint32(0, n);
    trailer.setUint8(4, header);
    frame.data = data.buffer;
    out.enqueue(frame);
  };
}

function decryptor(options: TransformOptions) {
  return async (frame: Frame, out: TransformStreamDefaultController<Frame>) => {
    const state = keys.get(options.key);
    const size = frame.data.byteLength - TRAILER;
    if (!state || size < 0) return;
    const { seen } = state;
    const trailer = new DataView(frame.data, size);
    const n = trailer.getUint32(0);
    const header = trailer.getUint8(4);
    if (header > size) return;
    // The node may not play something again that was already shown.
    if (n + WINDOW <= state.newest || seen[n % WINDOW] === n + 1) return;
    const clear = new Uint8Array(frame.data, 0, header);
    try {
      const plain = await crypto.subtle.decrypt(
        { name: "AES-GCM", iv: nonce(n), additionalData: clear },
        await state.key,
        new Uint8Array(frame.data, header, size - header),
      );
      const data = new Uint8Array(header + plain.byteLength);
      data.set(clear);
      data.set(new Uint8Array(plain), header);
      frame.data = data.buffer;
    } catch {
      return; // tampered with, or meant for someone else
    }
    seen[n % WINDOW] = n + 1;
    state.newest = Math.max(state.newest, n);
    out.enqueue(frame);
  };
}

(
  self as unknown as { onrtctransform: (event: { transformer: Transformer }) => void }
).onrtctransform = ({ transformer }) => {
  const { options, readable, writable } = transformer;
  // The port has to keep the whole transformer. Chromium sets it up a moment later, and forgets
  // it if it tidies up before that and nobody holds it. Then nothing ever comes out of it.
  options.next.onmessage = ({ data }: MessageEvent<string>) => (transformer.options.key = data);
  const transform = options.op === "encrypt" ? encryptor(options) : decryptor(options);
  readable
    .pipeThrough(new TransformStream({ transform }))
    .pipeTo(writable)
    .catch(() => {});
};

self.postMessage("started"); // calls wait for this
