import { isMacWebKit } from "./platform";

/**
 * How long new sound stays quiet, in milliseconds. Until about then it has gaps and
 * is stretched, while the connection fills its buffer.
 */
const SETTLING = 500;
/** The same, when we aren't told that something arrives. */
const UNTOLD = 3000;
/**
 * How much sound we ask the connection to buffer at first, and how long it keeps to that
 * once we hear something. By itself it starts with almost nothing, and gaps teach it more.
 */
const HEAD_START = 150;
const HEAD_START_FOR = 2500;
/**
 * After that it goes back to almost nothing, and has forgotten a gap when the next one comes. So
 * each gap makes us ask for more, until there was none for a minute. When packets got lost, that's
 * only what their copies need: waiting longer doesn't bring back the others.
 */
const MORE = 60;
const MOST = 160;
const FOR_COPIES = 100;
const QUIET = 60_000;
/** For this long after we were deafened gaps teach us nothing, as they are from when nothing came. */
const BACK = 1500;
/** How softly volumes change, in seconds. */
const FADE = 0.03;

// Not in TypeScript's DOM library yet.
type Context = AudioContext & { setSinkId?(output: string): Promise<void> };

/** Plays one remote audio track, with volume up to 200%. */
export class Player {
  #receiver: RTCRtpReceiver;
  /** How much it has to buffer, and since when. */
  #store = 0;
  #since = Infinity;
  /** When we last looked, and how many samples and packets were missing until then. */
  #seen = { at: 0, samples: 0, packets: 0 };
  #element = new Audio();
  #stream: MediaStream;
  #context: Context;
  #tap: { source: MediaStreamAudioSourceNode; gain: GainNode; meter: AnalyserNode } | null = null;
  #output: string;
  #volume = 1;
  #silent = false;
  /** When that last ended. */
  #back = -Infinity;
  #settled = false;

  constructor(receiver: RTCRtpReceiver, context: Context, output: string) {
    const { track } = receiver;
    this.#receiver = receiver;
    this.#stream = new MediaStream([track]);
    this.#context = context;
    this.#output = output;
    this.#element.autoplay = true;
    this.#element.srcObject = this.#stream;
    void this.setOutput(output);
    this.#element.play().catch(() => {});
    const settle = (wait: number) => {
      receiver.jitterBufferTarget = HEAD_START;
      setTimeout(() => {
        this.#settled = true;
        this.#apply();
      }, wait);
      setTimeout(() => this.#keep(this.#store), wait + HEAD_START_FOR);
    };
    settle(track.muted ? UNTOLD : SETTLING);
    track.addEventListener("unmute", () => this.#justBack || settle(SETTLING), { once: true });
  }

  /** Whether we were deafened a moment ago. Whoever came meanwhile needs no head start then. */
  get #justBack() {
    return this.#settled && performance.now() - this.#back < BACK;
  }

  /** Learns from gaps, once a second. It takes how many samples and packets were missing so far. */
  learn(samples: number, packets: number) {
    const now = performance.now();
    const before = this.#seen;
    if (now - before.at < 1000) return;
    this.#seen = { at: now, samples, packets };
    if (this.#silent || this.#justBack) {
      if (before.at) this.#since += now - before.at; // and we forget nothing meanwhile
      return;
    }
    const past = now - this.#since;
    const most = packets > before.packets ? FOR_COPIES : MOST;
    if (samples - before.samples > 240 && past > 0)
      this.#keep(Math.max(this.#store, Math.min(most, this.#store + MORE)));
    else if (past > QUIET) this.#keep(0);
  }

  #keep(store: number) {
    this.#receiver.jitterBufferTarget = this.#store = store;
    this.#since = performance.now();
  }

  set volume(volume: number) {
    this.#volume = volume;
    this.#apply();
  }

  set silent(silent: boolean) {
    if (this.#silent && !silent) this.#back = performance.now();
    this.#silent = silent;
    this.#apply();
  }

  /**
   * How loud the track is, from 0 to 1. Null at normal volume, when the
   * connection's statistics tell: Chromium's are measured after the volume.
   */
  get level(): number | null {
    if (!this.#tap) return null;
    const samples = new Float32Array(this.#tap.meter.fftSize);
    this.#tap.meter.getFloatTimeDomainData(samples);
    return samples.reduce((most, sample) => Math.max(most, Math.abs(sample)), 0);
  }

  /**
   * The element handles normal volumes, because browsers cancel echo best for
   * elements. Only louder than 100% needs the detour through Web Audio.
   *
   * The web view of macOS is different: an element that starts while the microphone
   * is on, as after deafening, plays through the system's voice processing, which is
   * made for speech and spoils music. Web Audio has an output of its own. It only
   * plays on the default device, but the voice processing leaves the others alone.
   */
  get #detour() {
    return this.#volume > 1 || (isMacWebKit && !this.#output);
  }

  #apply() {
    const silent = this.#silent || !this.#settled;
    const detour = this.#detour && !silent;
    this.#element.muted = silent || detour;
    this.#element.volume = Math.min(this.#volume, 1);
    if (detour || (this.#volume !== 1 && !silent)) {
      if (!this.#tap) {
        const source = this.#context.createMediaStreamSource(this.#stream);
        const gain = this.#context.createGain();
        gain.gain.value = 0;
        const meter = this.#context.createAnalyser();
        meter.fftSize = 8192; // as long as it takes until the next look at it
        source.connect(gain).connect(this.#context.destination);
        source.connect(meter);
        this.#tap = { source, gain, meter };
      }
      const volume = detour ? this.#volume : 0;
      this.#tap.gain.gain.setTargetAtTime(volume, this.#context.currentTime, FADE);
    } else {
      this.#tap?.source.disconnect();
      this.#tap?.gain.disconnect();
      this.#tap = null;
    }
  }

  /**
   * Web Audio has to move along. On the default device, others would hear it come back as an echo:
   * Chromium only cancels what the chosen one plays. WebKit can't move it.
   */
  async setOutput(output: string) {
    this.#output = output;
    this.#apply();
    try {
      await Promise.all([this.#element.setSinkId?.(output), this.#context.setSinkId?.(output)]);
    } catch {
      // The device is gone: keep playing on the current one.
    }
  }

  close() {
    this.silent = true;
    this.#element.srcObject = null;
  }
}
