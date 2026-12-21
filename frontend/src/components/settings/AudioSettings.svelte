<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { call } from "../../lib/services";
  import type { AudioSettings } from "../../lib/types";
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
  <label class="mb-3 block">
    <span class="mb-1 block text-[0.85rem] text-gray-300">{label}</span>
    <select
      class="field h-9 w-full cursor-pointer px-2 text-[0.92rem]"
      value={call.audio[field]}
      onchange={(e) => set({ [field]: e.currentTarget.value })}
    >
      <option value="">System default</option>
      {#each devices.filter((d) => d.deviceId && d.deviceId !== "default") as device, i (device.deviceId)}
        <option value={device.deviceId}>{device.label || `${label} ${i + 1}`}</option>
      {/each}
      {#if call.audio[field] && !devices.some((d) => d.deviceId === call.audio[field])}
        <option value={call.audio[field]}>The one you chose before</option>
      {/if}
    </select>
  </label>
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
