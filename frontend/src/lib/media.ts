import type { Player } from "./player";
import type { Participant, Share, ShareQuality } from "./types";

/** Of cameras, from the smallest. */
const SIZES = ["small", "medium", "large"] as const;

/** How we send a picture: a screen as its owner chose, a camera as large as others see it. */
export type Quality = ShareQuality | (typeof SIZES)[number];

export const QUALITY: Record<
  Quality,
  { fps: number; kbps: number; hint: string; keep: RTCDegradationPreference; lines?: number }
> = {
  text: { fps: 15, kbps: 4000, hint: "detail", keep: "maintain-resolution" },
  balanced: { fps: 30, kbps: 5000, hint: "detail", keep: "balanced" },
  motion: { fps: 60, kbps: 8000, hint: "motion", keep: "maintain-framerate" },
  large: { fps: 30, kbps: 1000, hint: "motion", keep: "maintain-framerate", lines: 720 },
  medium: { fps: 30, kbps: 350, hint: "motion", keep: "maintain-framerate", lines: 360 },
  small: { fps: 30, kbps: 150, hint: "motion", keep: "maintain-framerate", lines: 180 },
};

/**
 * How sharp our camera has to be, by what the others show large (see `view` in Participant), how
 * many people share their windows, and what their lines take. If someone's takes less than what
 * others need, they get a second picture of that size.
 */
export function cameraSizes(
  id: string,
  others: Pick<Participant, "view" | "most">[],
): [Quality, Quality?] {
  const people = others.length + 1;
  const all = people > 12 ? 0 : people > 4 ? 1 : 2;
  const takes = others.map(({ most }) => (most ? SIZES.indexOf(most) : 2));
  const needs = others.map(({ view }, i) =>
    Math.min(takes[i], view === id ? 2 : view === "all" ? all : 0),
  );
  const [first, least] = [Math.max(0, ...needs), Math.min(2, ...takes)];
  return least < first ? [SIZES[first], SIZES[least]] : [SIZES[first]];
}

/** How long after a lost connection we look for the screens that we were watching. */
export const REWATCH_FOR = 45_000;

/** Our place for a microphone, a screen or a camera. */
export interface Slot {
  /** The share's id. */
  readonly id: string;
  readonly kind: Share["kind"];
  /** Empty. It gives what we send the share's id. */
  readonly stream: MediaStream;
  /** Whether something is being shared in it. After that it's free for the next. */
  busy: boolean;
  video: MediaStreamTrack | null;
  audio: MediaStreamTrack | null;
  quality: Quality | null;
  /** Null until something was published in it. */
  line: Line | null;
}

/** The part of the connection that carries one share. Microphones have no video. */
export interface Line {
  video: RTCRtpTransceiver | null;
  audio: RTCRtpTransceiver;
  /** What the video is limited to. */
  quality?: Quality | null;
}

/** Something we receive. */
export interface Incoming {
  track: MediaStreamTrack;
  player: Player | null;
}

export function newSlot(kind: Slot["kind"]): Slot {
  const stream = new MediaStream();
  const { id } = stream;
  return { id, kind, stream, busy: false, video: null, audio: null, quality: null, line: null };
}

/** Sends what is in a slot over a line, or nothing. */
export async function feed(line: Line, slot: Slot | null) {
  const { audio = null, video = null, quality = null } = slot ?? {};
  if (line.audio.sender.track !== audio) await line.audio.sender.replaceTrack(audio);
  if (line.video && line.video.sender.track !== video) {
    await line.video.sender.replaceTrack(video);
    line.quality = null;
  }
  if (line.video && video && quality && line.quality !== quality) {
    line.quality = quality;
    const done = await limit(line.video.sender, quality);
    if (!done && line.quality === quality) line.quality = null; // the next feed tries again
  }
}

const limiting = new WeakMap<RTCRtpSender, ReturnType<typeof queue>>();

/** One at a time for each sender: changes that overlap fail. Tells whether it worked. */
export function limit(sender: RTCRtpSender, quality: Quality) {
  let turn = limiting.get(sender);
  if (!turn) limiting.set(sender, (turn = queue()));
  return turn(async () => {
    const { fps, kbps, keep, lines } = QUALITY[quality];
    const { width = 0, height = 0 } = sender.track?.getSettings() ?? {};
    const params = sender.getParameters();
    params.degradationPreference = keep;
    for (const encoding of params.encodings) {
      encoding.maxBitrate = kbps * 1000;
      encoding.maxFramerate = fps;
      if (lines) encoding.scaleResolutionDownBy = Math.max(1, Math.min(width, height) / lines);
    }
    try {
      await sender.setParameters(params);
      return params.encodings.length > 0;
    } catch (error) {
      if (sender.transport?.state !== "closed") console.warn("limit share", error);
      return false;
    }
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

/** How sound is sent. By itself Opus takes 32 kbit/s and mixes everything down to mono. */
const SOUND = {
  voice: ["maxaveragebitrate=64000"],
  screen: ["stereo=1", "maxaveragebitrate=128000"],
};

/**
 * Changes a description so that it asks for better sound. The other side's says how
 * we send, and our own whether we play in stereo. `kindOf` gets the id of a section
 * for sound.
 */
export function tuneSound(sdp: string, kindOf: (mid?: string) => keyof typeof SOUND) {
  const sections = sdp.split(/^(?=m=)/m).map((section) => {
    const opus = /^a=rtpmap:(\d+) opus\//im.exec(section)?.[1];
    if (!section.startsWith("m=audio") || !opus) return section;
    const wanted = SOUND[kindOf(/^a=mid:(\S+)/m.exec(section)?.[1])];
    return section.replace(new RegExp(`^(a=fmtp:${opus} )(.*)`, "m"), (_, start, now: string) => {
      const rest = now.split(";").filter((p) => !/^\s*(stereo|maxaveragebitrate)=/.test(p));
      return start + [...rest, ...wanted].join(";");
    });
  });
  return sections.join("");
}

/** Lets the first pictures start at 1.5 Mbit/s, and not at the little that voices needed before. */
export const startFast = (sdp: string) =>
  sdp.replace(/^a=fmtp:\d+ profile-id=0.*$/m, "$&;x-google-start-bitrate=1500");

/** Asks for lost sound again. By themselves, browsers do that only for pictures. */
export const askAgain = (sdp: string) =>
  sdp.replace(/^a=rtpmap:(\d+) (opus|red)\/.*$/gim, "$&\r\na=rtcp-fb:$1 nack");

/** Runs tasks one after another, whether or not earlier ones failed. */
export function queue() {
  let last: Promise<unknown> = Promise.resolve();
  return <T>(task: () => Promise<T>): Promise<T> => {
    const next = last.then(task, task);
    last = next.catch(() => {});
    return next;
  };
}
