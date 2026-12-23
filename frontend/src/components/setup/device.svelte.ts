/**
 * Sept's use of a microphone or camera, which the system asks people about. That only
 * happens on a click. What it opens is closed again at once, except for a microphone that
 * someone is watching: that one goes on until they leave.
 */
export class Device {
  /** "missing" is when there is none, and "stuck" when it didn't start. */
  state = $state<"new" | "asking" | "yes" | "no" | "missing" | "stuck">("new");
  /** Whether the microphone is on. */
  live = $state(false);

  #watched = false;
  #stream: MediaStream | null = null;
  #context: AudioContext | null = null;
  #meter: AnalyserNode | null = null;
  #samples = new Uint8Array(512);

  constructor(readonly kind: "microphone" | "camera") {}

  /** Someone is looking. With `listen`, they see how loud the microphone is. */
  async enter(listen: boolean) {
    this.#watched = listen;
    // Not every web view knows this. Then the question just has its answer already.
    const name = this.kind as PermissionName;
    const known = await navigator.permissions?.query({ name }).catch(() => null);
    if (known?.state === "granted" && this.state === "new") this.state = "yes";
  }

  async ask() {
    if (this.state === "asking" || this.state === "yes") return;
    this.state = "asking";
    try {
      const wanted = this.kind === "camera" ? { video: true } : { audio: true };
      this.#stream = await navigator.mediaDevices.getUserMedia(wanted);
      this.state = "yes";
      // They may have left while the system was asking.
      if (this.kind === "microphone" && this.#watched) this.#listen(this.#stream);
      else this.#stop();
    } catch (err) {
      this.#stop();
      const { name } = err as DOMException;
      if (this.state === "yes") return; // only the meter failed
      if (name === "NotAllowedError") this.state = "no";
      else if (name === "NotReadableError" || name === "AbortError") this.state = "stuck";
      else this.state = "missing";
    }
  }

  /** How loud the microphone is, from 0 to 1. */
  level = () => {
    if (!this.#meter) return 0;
    this.#meter.getByteTimeDomainData(this.#samples);
    let sum = 0;
    for (const s of this.#samples) sum += ((s - 128) / 128) ** 2;
    return Math.min(1, Math.sqrt(sum / this.#samples.length) * 5);
  };

  leave() {
    this.#watched = false;
    this.#stop();
  }

  #listen(stream: MediaStream) {
    this.#context = new AudioContext();
    this.#meter = new AnalyserNode(this.#context, { fftSize: this.#samples.length });
    this.#context.createMediaStreamSource(stream).connect(this.#meter);
    this.live = true;
  }

  #stop() {
    for (const track of this.#stream?.getTracks() ?? []) track.stop();
    void this.#context?.close();
    this.#stream = this.#context = this.#meter = null;
    this.live = false;
  }
}
