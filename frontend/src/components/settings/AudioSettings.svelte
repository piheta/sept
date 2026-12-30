<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { call } from "../../lib/services";
  import type { AudioSettings } from "../../lib/types";
  import Choice from "../ui/Choice.svelte";
  import Toggle from "../ui/Toggle.svelte";

  let inputs = $state.raw<MediaDeviceInfo[]>([]);
  let outputs = $state.raw<MediaDeviceInfo[]>([]);
  let cameras = $state.raw<MediaDeviceInfo[]>([]);

  async function refresh() {
    await app.attempt(
      "Couldn't list your devices",
      async () => ({ inputs, outputs, cameras } = await call.devices()),
    );
  }

  $effect(() => {
    void refresh();
    navigator.mediaDevices?.addEventListener("devicechange", refresh);
    return () => navigator.mediaDevices?.removeEventListener("devicechange", refresh);
  });

  const set = (settings: Partial<AudioSettings>) =>
    app.attempt("Couldn't change the settings", () => call.setAudio(settings));
</script>

{#snippet picker(label: string, devices: MediaDeviceInfo[], field: "input" | "output" | "camera")}
  {const chosen = $derived(call.audio[field])}
  {const known = $derived(devices.filter((d) => d.deviceId && d.deviceId !== "default"))}
  <div class="mb-3">
    <Choice
      {label}
      options={[
        { value: "", label: "System default" },
        ...known.map((d, i) => ({ value: d.deviceId, label: d.label || `${label} ${i + 1}` })),
        ...(chosen && !devices.some((d) => d.deviceId === chosen)
          ? [{ value: chosen, label: "The one you chose before" }]
          : []),
      ]}
      value={chosen}
      onpick={(id) => set({ [field]: id })}
    />
  </div>
{/snippet}

{@render picker("Microphone", inputs, "input")}
{@render picker("Speakers", outputs, "output")}
{@render picker("Camera", cameras, "camera")}

{#if !cameras.length}
  <p class="mb-3 text-[0.84rem] text-gray-400">
    Your cameras show up here once you have turned one on in a call.
  </p>
{/if}
{#if inputs.length && inputs.every((d) => !d.label)}
  <p class="mb-3 text-[0.84rem] text-gray-400">
    Device names appear once Sept may use your microphone. Join a call to allow it.
  </p>
{/if}

<div class="divide-y divide-line border-t border-line">
  <Toggle
    label="Noise suppression"
    hint="Filters out fans, typing and background hum"
    checked={call.audio.noiseSuppression}
    onchange={(noiseSuppression) => set({ noiseSuppression })}
  />
  <Toggle
    label="Echo cancellation"
    hint="Turn off only if everyone wears headphones"
    checked={call.audio.echoCancellation}
    onchange={(echoCancellation) => set({ echoCancellation })}
  />
  <Toggle
    label="Automatic volume"
    hint="Evens out your microphone level"
    checked={call.audio.autoGain}
    onchange={(autoGain) => set({ autoGain })}
  />
</div>
