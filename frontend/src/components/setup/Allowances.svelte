<script lang="ts">
  import { desktop } from "../../lib/desktop.svelte";
  import Allow from "./Allow.svelte";
  import type { Device } from "./device.svelte";

  /** What Sept may use on a Mac, which asks about each of them, but only after a click here. */
  type Props = {
    mic: Device;
    camera: Device;
    heading: (node: HTMLElement) => void;
  };
  let { mic, camera, heading }: Props = $props();

  let asking = $state(false);
  let denied = $state(false);

  async function askToNotify() {
    asking = true;
    desktop.want(true);
    await desktop.ask().catch(() => {});
    asking = false;
    denied = !desktop.status?.notifies;
  }

  /** Where to allow it later, as a Mac asks only once. */
  const refused = (page: string) =>
    `Not allowed. You can change that in System Settings → ${page}.`;

  function hint(device: Device, purpose: string) {
    const page = device.kind === "camera" ? "Camera" : "Microphone";
    switch (device.state) {
      case "no":
        return refused(`Privacy & Security → ${page}`);
      case "missing":
        return `No ${device.kind} was found. You can connect one later.`;
      case "stuck":
        return `The ${device.kind} didn't start. Another app may be using it.`;
    }
    return purpose;
  }
</script>

<h1
  class="text-[clamp(1.7rem,3.4vh,2.3rem)] leading-tight font-semibold tracking-[-0.02em] outline-none short:text-[1.2rem]"
  tabindex="-1"
  {@attach heading}
>
  What may Sept use?
</h1>
<p class="mt-1.5 text-gray-300 short:hidden">All of it is optional, and you can change it later.</p>
<ul class="card mt-4 w-full max-w-[27rem] divide-y divide-line bg-white/5 px-3.5 short:mt-2">
  <Allow
    icon="mic"
    label="Microphone"
    state={mic.state}
    hint={mic.live
      ? "Say something, and watch the hills."
      : hint(mic, "So that others can hear you in calls.")}
    onask={() => void mic.ask()}
  />
  <Allow
    icon="video"
    label="Camera"
    state={camera.state}
    hint={hint(
      camera,
      camera.state === "yes"
        ? "It's off again until you turn it on."
        : "Only when you turn it on in a call.",
    )}
    onask={() => void camera.ask()}
  />
  <Allow
    icon="bell"
    label="Notifications"
    state={asking ? "asking" : desktop.status?.notifies ? "yes" : denied ? "no" : "new"}
    hint={denied && !asking && !desktop.status?.notifies
      ? refused("Notifications")
      : "For messages when you're away."}
    onask={() => void askToNotify()}
  />
</ul>
