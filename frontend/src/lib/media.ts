import type { Player } from "./player";
import type { ShareQuality } from "./types";

export const QUALITY: Record<
  ShareQuality,
  { fps: number; kbps: number; hint: string; keep: RTCDegradationPreference }
> = {
  text: { fps: 15, kbps: 4000, hint: "detail", keep: "maintain-resolution" },
  balanced: { fps: 30, kbps: 5000, hint: "detail", keep: "balanced" },
  motion: { fps: 60, kbps: 8000, hint: "motion", keep: "maintain-framerate" },
};

/** Our place for a microphone or a screen, whichever ways it goes to the others. */
export interface Slot {
  /** The share's id. */
  readonly id: string;
  readonly kind: "mic" | "screen";
  /** Empty. It gives what we send the share's id. */
  readonly stream: MediaStream;
  /** Whether something is being shared in it. After that it's free for the next. */
  busy: boolean;
  video: MediaStreamTrack | null;
  audio: MediaStreamTrack | null;
  quality: ShareQuality | null;
  /** Where it goes to the node. */
  node: Line | null;
}

/** The part of a connection that carries one share. Only screens have video. */
export interface Line {
  video: RTCRtpTransceiver | null;
  audio: RTCRtpTransceiver;
}

/** Something we receive. */
export interface Incoming {
  track: MediaStreamTrack;
  player: Player | null;
}

export function newSlot(kind: Slot["kind"]): Slot {
  const stream = new MediaStream();
  const { id } = stream;
  return { id, kind, stream, busy: false, video: null, audio: null, quality: null, node: null };
}

/** Sends what is in a slot over a line, or nothing. */
export async function feed(line: Line, slot: Slot | null) {
  const { audio = null, video = null, quality = null } = slot ?? {};
  if (line.audio.sender.track !== audio) await line.audio.sender.replaceTrack(audio);
  if (line.video && line.video.sender.track !== video) {
    await line.video.sender.replaceTrack(video);
    if (video && quality) await limit(line.video.sender, quality);
  }
}

const limiting = new WeakMap<RTCRtpSender, ReturnType<typeof queue>>();

/** One at a time for each sender: changes that overlap fail. */
export function limit(sender: RTCRtpSender, quality: ShareQuality) {
  let turn = limiting.get(sender);
  if (!turn) limiting.set(sender, (turn = queue()));
  return turn(async () => {
    const { fps, kbps, keep } = QUALITY[quality];
    const params = sender.getParameters();
    params.degradationPreference = keep;
    for (const encoding of params.encodings) {
      encoding.maxBitrate = kbps * 1000;
      encoding.maxFramerate = fps;
    }
    await sender.setParameters(params).catch((error) => {
      if (sender.transport?.state !== "closed") console.warn("limit share", error);
    });
  });
}

/** VP9 first: it keeps text sharper at the same bit rate. */
export function preferCodecs(transceiver: RTCRtpTransceiver) {
  const rank = (codec: RTCRtpCodec) => {
    if (/vp9/i.test(codec.mimeType))
      return /profile-id=0/.test(codec.sdpFmtpLine ?? "profile-id=0") ? 0 : -1;
    if (/vp8/i.test(codec.mimeType)) return 1;
    if (/rtx/i.test(codec.mimeType)) return 2;
    return -1;
  };
  const codecs = (RTCRtpSender.getCapabilities("video")?.codecs ?? []).filter((c) => rank(c) >= 0);
  transceiver.setCodecPreferences(codecs.sort((a, b) => rank(a) - rank(b)));
}

/** Runs tasks one after another, whether or not earlier ones failed. */
export function queue() {
  let last: Promise<unknown> = Promise.resolve();
  return <T>(task: () => Promise<T>): Promise<T> => {
    const next = last.then(task, task);
    last = next.catch(() => {});
    return next;
  };
}
