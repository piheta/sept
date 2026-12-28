<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { IconName } from "../../lib/icons";
  import { popouts, type Popout } from "../../lib/popouts.svelte";
  import { oncallshortcut } from "../../lib/shortcuts";
  import { call } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import LiveBadge from "../ui/LiveBadge.svelte";
  import VolumeSlider from "../ui/VolumeSlider.svelte";

  /**
   * All there is in the window of a screen. Tips and menus appear in the main window, so
   * there can't be any here.
   */
  let { popout }: { popout: Popout } = $props();

  const page = $derived(popout.window.document);
  const stream = $derived(call.streams[popout.id]);
  const name = $derived(`${app.nameOf(popout.owner, app.callServer)}'s screen`);
  $effect(() => {
    page.title = name;
  });

  let shown = $state<MediaStream | null>(null);
  let filled = $state(false);

  function fill() {
    const done = page.fullscreenElement
      ? page.exitFullscreen()
      : page.documentElement.requestFullscreen();
    done.catch(() => {}); // the window's own button does the same
  }

  $effect(() => {
    const changed = () => (filled = !!page.fullscreenElement);
    page.addEventListener("fullscreenchange", changed);
    page.addEventListener("keydown", oncallshortcut);
    return () => {
      page.removeEventListener("fullscreenchange", changed);
      page.removeEventListener("keydown", oncallshortcut);
    };
  });
</script>

{#snippet button(icon: IconName, label: string, run: () => void)}
  <button
    type="button"
    class="flex size-8 shrink-0 items-center justify-center rounded-md bg-black/60 text-gray-200 hover:text-white"
    aria-label={label}
    title={label}
    onclick={run}
  >
    <Icon name={icon} />
  </button>
{/snippet}

<main class="group fixed inset-0 flex items-center justify-center bg-black">
  {#if stream}
    <!-- Sound is played by the call engine, in the main window. -->
    <video
      class="size-full object-contain"
      autoplay
      playsinline
      muted
      aria-label={name}
      onloadeddata={() => (shown = stream)}
      ondblclick={fill}
      {@attach (node) => {
        node.srcObject = stream;
        return () => (node.srcObject = null);
      }}
    ></video>
  {/if}
  {#if !stream || shown !== stream}
    <p class="absolute animate-pulse text-[0.88rem] text-gray-300" role="status">
      {call.status === "reconnecting" ? "Connection lost. Reconnecting" : "Waiting for picture"}
    </p>
  {/if}

  <div
    class="absolute inset-x-2 bottom-2 flex items-end gap-2 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100"
  >
    <span
      class="flex min-w-0 items-center gap-1.5 rounded-md bg-black/60 px-1.5 text-[0.78rem] leading-6"
    >
      <LiveBadge />
      <span class="truncate">{name}</span>
    </span>
    <div class="ml-auto w-44 min-w-24 rounded-md bg-black/60">
      <VolumeSlider id={popout.owner} of="screen" />
    </div>
    {@render button(
      filled ? "minimize" : "maximize",
      filled ? "Exit full screen" : "Full screen",
      fill,
    )}
    {#if stream}
      {@render button("eye-off", "Stop watching", () => call.unwatch(popout.id))}
    {/if}
    {@render button("x", "Close window", () => popouts.close(popout.id))}
  </div>
</main>
