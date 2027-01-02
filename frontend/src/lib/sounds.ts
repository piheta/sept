export type Sound =
  "message" | "mention" | "join" | "leave" | "live" | "hangup" | "mute" | "unmute";

/** Frequencies in Hz, played one after another. */
const tunes: Record<Sound, number[]> = {
  message: [660],
  mention: [660, 880],
  join: [440, 660],
  leave: [660, 440],
  live: [880, 660, 880],
  hangup: [440, 330, 220],
  mute: [330],
  unmute: [440],
};

let context: AudioContext | undefined;
let quiet: ReturnType<typeof setTimeout>;
let awake = false;

/** Lets go of the speakers after a moment, or a Mac wouldn't fall asleep. */
function rest() {
  clearTimeout(quiet);
  if (!awake) quiet = setTimeout(() => void context?.suspend(), 2000);
}

/** Whether to stay ready for the next sound after one was played. */
export function stayAwake(on: boolean) {
  awake = on;
  rest();
}

export function play(sound: Sound) {
  try {
    context ??= new AudioContext();
    void context.resume();
    rest();
    const step = 0.09;
    tunes[sound].forEach((frequency, i) => {
      const at = context!.currentTime + i * step;
      const tone = context!.createOscillator();
      const gain = context!.createGain();
      tone.type = "sine";
      tone.frequency.value = frequency;
      gain.gain.setValueAtTime(0, at);
      gain.gain.linearRampToValueAtTime(0.07, at + 0.01);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + step * 2);
      tone.connect(gain).connect(context!.destination);
      tone.start(at);
      tone.stop(at + step * 2);
    });
  } catch {
    // No audio output: nothing to hear anyway.
  }
}
