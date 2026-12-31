<script lang="ts">
  import { untrack } from "svelte";
  import { app } from "../../lib/app.svelte";
  import { personMenu } from "../../lib/menus";
  import { call } from "../../lib/services";
  import type { Participant } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";

  type Props = {
    person: Participant;
    small?: boolean;
    /** Whether the window can be seen. */
    awake: boolean;
    /** Makes their camera large, or shows the others again. */
    onpick?: (e: MouseEvent) => void;
  };
  let { person, small = false, awake, onpick }: Props = $props();
  const speaking = $derived(!!call.speaking[person.session]);
  const own = $derived(person.device === app.me?.device);

  /** Empty if it's off or hidden. */
  const camera = $derived(app.cameraOf(person));
  const hidden = $derived(!camera && person.shares.some((s) => s.kind === "camera"));
  const stream = $derived(call.streams[camera]);
  /** The stream the picture has arrived of. Until then the avatar stays. */
  let arrived = $state.raw<MediaStream | null>(null);
  const filmed = $derived(!!stream && arrived === stream);
  let width = $state(0);
  let height = $state(0);

  let inView = $state(true);

  // Unlike screens, cameras come without asking, but only while they can be seen.
  $effect(() => {
    const id = camera;
    if (!id || own || !inView || !awake || call.status !== "connected") return;
    untrack(() => call.watch(id));
    return () => call.unwatch(id);
  });

  function openMenu(e: MouseEvent) {
    if (e.detail < 2) personMenu(e, person.key, app.callServer);
  }

  function watchView(node: HTMLElement) {
    const observer = new IntersectionObserver(
      (entries) => (inView = entries.at(-1)!.isIntersecting),
    );
    observer.observe(node);
    return () => observer.disconnect();
  }
</script>

<button
  type="button"
  aria-label="{app.nameOf(person.key, app.callServer)}{person.deafened
    ? ', deafened'
    : person.muted
      ? ', muted'
      : ''}{hidden ? ', camera hidden' : camera ? ', camera on' : ''}"
  aria-haspopup="menu"
  class="card relative flex size-full items-center justify-center overflow-hidden bg-panel hover:bg-lift"
  onclick={(e) => (camera && onpick ? onpick(e) : openMenu(e))}
  oncontextmenu={openMenu}
  {@attach watchView}
>
  {#if !filmed}
    <Avatar
      id={person.key}
      size={small ? "2rem" : "clamp(2rem, 32%, 5.5rem)"}
      class={small ? "mb-4" : "!h-auto"}
    />
  {/if}
  {#if stream}
    <!-- Fills the tile, but nobody loses their head because they film upright. -->
    <video
      class="absolute inset-0 size-full {height > width
        ? 'bg-black/45 object-contain'
        : 'object-cover'} {own ? '-scale-x-100' : ''} {filmed ? '' : 'invisible'}"
      autoplay
      playsinline
      muted
      bind:videoWidth={width}
      bind:videoHeight={height}
      onloadeddata={() => (arrived = stream)}
      {@attach (node) => {
        node.srcObject = stream;
        return () => (node.srcObject = null);
      }}
    ></video>
  {/if}
  <span
    class="pointer-events-none absolute inset-0 rounded-[inherit] transition-shadow duration-100 {speaking
      ? 'shadow-[inset_0_0_0_2px_var(--color-ok),inset_0_0_16px_rgb(52_211_153/0.28)]'
      : ''}"
  ></span>
  <span
    class="absolute bottom-1 left-1 flex max-w-[calc(100%-0.5rem)] items-center gap-1 rounded-md px-1.5 text-[0.78rem] leading-5 {filmed
      ? 'bg-black/55'
      : 'bg-black/35'}"
  >
    {#if person.deafened}<Icon name="headphones-off" class="text-bad" />
    {:else if person.muted}<Icon name="mic-off" class="text-bad" />{/if}
    {#if hidden}<Icon name="video-off" />{/if}
    <span class="truncate">{app.nameOf(person.key, app.callServer)}</span>
  </span>
</button>
