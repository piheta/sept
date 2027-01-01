<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { IconName } from "../../lib/icons";
  import { popouts, type Popout } from "../../lib/popouts.svelte";
  import { oncallshortcut } from "../../lib/shortcuts";
  import { call } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import LiveBadge from "../ui/LiveBadge.svelte";
  import VolumeSlider from "../ui/VolumeSlider.svelte";
  import Waiting from "./Waiting.svelte";

  /**
   * All there is in the window of a screen. Tips and menus appear in the main window, so
   * there can't be any here.
   */
  let { popout }: { popout: Popout } = $props();

  /** For what only shows with the pointer over the window, or the keyboard in it. */
  const appears =
    "opacity-0 transition-opacity group-over:opacity-100 group-has-focus-visible:opacity-100";
  const page = $derived(popout.window.document);
  const stream = $derived(call.streams[popout.id]);
  const name = $derived(`${app.nameOf(popout.owner, app.callServer)}'s screen`);
  $effect(() => {
    page.title = name;
  });

  let shown = $state<MediaStream | null>(null);

  function fill() {
    const done = page.fullscreenElement
      ? page.exitFullscreen()
      : page.documentElement.requestFullscreen();
    done.catch(() => {}); // the system can refuse it
  }

  $effect(() => {
    const changed = () => (popout.filled = !!page.fullscreenElement);
    page.addEventListener("fullscreenchange", changed);
    page.addEventListener("keydown", oncallshortcut);
    return () => {
      page.removeEventListener("fullscreenchange", changed);
      page.removeEventListener("keydown", oncallshortcut);
    };
  });
</script>

{#snippet button(icon: IconName, label: string, run: () => void, pressed?: boolean)}
  <button
    type="button"
    class="flex size-8 shrink-0 items-center justify-center rounded-md bg-black/60 text-gray-200 over:text-white aria-pressed:bg-white/85 aria-pressed:text-black"
    aria-label={label}
    aria-pressed={pressed}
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
    {#if call.status === "reconnecting"}
      <p class="absolute animate-pulse text-[0.88rem] text-gray-300" role="status">
        Connection lost. Reconnecting
      </p>
    {:else}
      <Waiting />
    {/if}
  {/if}

  <!-- Stands in for a title bar, which there is none of on a Mac. -->
  <div class="absolute inset-x-2 top-2 flex items-start justify-between gap-2 {appears}">
    <span
      class="flex min-w-0 items-center gap-1.5 rounded-md bg-black/60 px-1.5 text-[0.78rem] leading-6"
    >
      <LiveBadge />
      <span class="truncate">{name}</span>
    </span>
    <div class="flex gap-1.5">
      {@render button(
        popout.filled ? "minimize" : "maximize",
        popout.filled ? "Exit full screen" : "Full screen",
        fill,
      )}
      {@render button("x", "Close window", () => popouts.close(popout.id))}
    </div>
  </div>
  <div class="absolute right-2 bottom-2 flex gap-1.5 {appears}">
    <VolumeSlider id={popout.owner} of="screen" folded />
    {#if !popout.filled}
      {@render button("pin", "Keep on top", () => (popouts.onTop = !popouts.onTop), popouts.onTop)}
    {/if}
    {#if stream}
      {@render button("eye-off", "Stop watching", () => call.unwatch(popout.id))}
    {/if}
  </div>
</main>
