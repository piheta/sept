/** Plays one remote audio track, with volume up to 200%. */
export class Player {
  #element = new Audio();
  #stream: MediaStream;
  #context: AudioContext;
  #tap: { source: MediaStreamAudioSourceNode; gain: GainNode; meter: AnalyserNode } | null = null;
  #volume = 1;
  #silent = false;

  constructor(track: MediaStreamTrack, context: AudioContext, output: string) {
    this.#stream = new MediaStream([track]);
    this.#context = context;
    this.#element.autoplay = true;
    this.#element.srcObject = this.#stream;
    void this.setOutput(output);
    this.#element.play().catch(() => {});
  }

  set volume(volume: number) {
    this.#volume = volume;
    this.#apply();
  }

  set silent(silent: boolean) {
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

  // The element handles normal volumes, because browsers cancel echo best for
  // elements. Only louder than 100% needs the detour through Web Audio.
  #apply() {
    const boosted = this.#volume > 1 && !this.#silent;
    this.#element.muted = this.#silent || boosted;
    this.#element.volume = Math.min(this.#volume, 1);
    if (this.#volume !== 1 && !this.#silent) {
      if (!this.#tap) {
        const source = this.#context.createMediaStreamSource(this.#stream);
        const gain = this.#context.createGain();
        const meter = this.#context.createAnalyser();
        meter.fftSize = 8192; // as long as it takes until the next look at it
        source.connect(gain).connect(this.#context.destination);
        source.connect(meter);
        this.#tap = { source, gain, meter };
      }
      this.#tap.gain.gain.value = boosted ? this.#volume : 0;
    } else {
      this.#tap?.source.disconnect();
      this.#tap?.gain.disconnect();
      this.#tap = null;
    }
  }

  async setOutput(output: string) {
    try {
      await this.#element.setSinkId?.(output);
    } catch {
      // The device is gone: keep playing on the current one.
    }
  }

  close() {
    this.silent = true;
    this.#element.srcObject = null;
  }
}
