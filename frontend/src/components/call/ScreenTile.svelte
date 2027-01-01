<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import { fade } from "svelte/transition";
  import { app } from "../../lib/app.svelte";
  import { screenMenu } from "../../lib/menus";
  import { canPopOut } from "../../lib/platform";
  import { popouts } from "../../lib/popouts.svelte";
  import { call } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Beside from "./Beside.svelte";
  import Waiting from "./Waiting.svelte";

  /** How long the stream stays after the pointer left, in ms, until it has faded. */
  const CLOSES = 250;

  type Props = {
    id: string;
    /** The id of whoever shares it. */
    owner: string;
    small?: boolean;
    filled?: boolean;
    alone?: boolean;
    /** Makes it large, or shows the others again if it's alone. */
    onpick?: (e: MouseEvent) => void;
    onfill?: () => void;
  };
  let { id, owner, small = false, filled = false, alone = false, onpick, onfill }: Props = $props();

  const own = $derived(call.sharing.includes(id));
  const watching = $derived(call.watching.includes(id));
  const stream = $derived(call.streams[id]);
  const name = $derived(own ? "Your screen" : `${app.nameOf(owner, app.callServer)}'s screen`);

  /** The stream the picture has arrived of. Until then there is an old one, see STILL in picture.ts. */
  let shown = $state<MediaStream | null>(null);
  const still = $derived(app.stills[`${call.server}/${id}`]);

  // Before anyone clicks, so that it's there at once. A screen that only just began has none yet.
  $effect(() => {
    if (own || watching) return;
    const look = () => app.lookAt(call.server, [{ id }]);
    look();
    const timer = setInterval(look, 5000);
    return () => clearInterval(timer);
  });

  const live = $derived(!!stream && shown === stream);
  /** It was there before this tile, so nobody has to be seen coming to it. */
  const before = untrack(() => stream);

  /** The pointer is on a screen that we don't watch, or the keyboard. */
  let resting = $state(false);
  /** The side that it came from. */
  let side = $state(1);
  /** The pointer came, but hasn't moved here yet. Maybe only the tiles did. */
  let came = false;
  /** Not when the stream was taken from us, as our line is too slow or another screen has it. */
  const looking = $derived(resting && call.glancing === id);

  // Not again until the pointer comes back, or "Stop watching" would go on with this.
  $effect(() => {
    if (own || watching || popouts.has(id)) resting = false;
  });

  function arrive() {
    resting = true;
    call.glance(id); // at once, as each moment until the click is one less to wait
  }

  function leave() {
    const was = id;
    came = resting = false;
    setTimeout(() => !resting && call.glancing === was && call.glance(""), CLOSES);
  }

  // The tile can go while the pointer is on it, and then nobody says that it left.
  onDestroy(leave);

  function move(e: PointerEvent) {
    if (!came || call.status !== "connected" || !(e.movementX || e.movementY)) return;
    came = false;
    if (!own && !watching && !popouts.has(id)) arrive();
  }

  const stop = () => app.attempt("Couldn't stop sharing", () => call.stopShare(id));
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="group card relative flex size-full items-center justify-center overflow-hidden bg-black/45 [container-type:size]"
  oncontextmenu={(e) => watching && !own && screenMenu(e, id, owner)}
  onpointerenter={(e) => {
    came = e.pointerType === "mouse";
    const box = e.currentTarget.getBoundingClientRect();
    if (!watching) side = e.clientX < box.left + box.width / 2 ? -1 : 1;
  }}
  onpointermove={move}
  onpointerleave={leave}
>
  {#if !popouts.has(id)}
    {#if still && !own && !(watching && live)}
      <!-- A little blurred, as it's small, and not what is on the screen now. -->
      <img
        src={still.url}
        alt=""
        class="absolute size-full scale-105 object-contain blur-[1.2cqw] transition-opacity duration-400 {looking ||
        watching
          ? 'opacity-85'
          : 'opacity-50'}"
        out:fade={{ delay: 250, duration: 100 }}
      />
    {/if}
    {#if stream}
      <!-- Sound is played by the call engine, so volume and deafen apply to it. -->
      <video
        class="absolute size-full object-contain transition-opacity duration-300 {live &&
        (looking || own || watching)
          ? ''
          : 'opacity-0'}"
        autoplay
        playsinline
        muted
        aria-label={name}
        onloadeddata={() => (shown = stream)}
        data-screen={onfill && id}
        {@attach (node) => {
          node.srcObject = stream;
          return () => (node.srcObject = null);
        }}
      ></video>
    {/if}
  {/if}

  {#if popouts.has(id)}
    <button
      type="button"
      class="flex size-full flex-col items-center justify-center gap-1 pb-4 text-[0.82rem] text-gray-300 hover:bg-white/5"
      aria-label="Bring back: {name}"
      onclick={() => popouts.close(id)}
    >
      <Icon name="pop-out" size={small ? "1.2rem" : "1.6rem"} />
      {#if !small}<span>In its own window</span>{/if}
      <span class="font-semibold text-gray-200">Bring back</span>
    </button>
  {:else if own || watching}
    {#if !live}
      <Waiting below />
    {/if}

    {#if onpick}
      <button
        type="button"
        class="absolute inset-0 rounded-[inherit]"
        aria-label="{alone ? 'Show all' : 'Make larger'}: {name}"
        data-screen={onfill && id}
        onclick={onpick}
      ></button>
    {/if}

    {#if !small}
      <div
        class="absolute top-1.5 right-1.5 flex gap-0.5 [@container_(max-height:4.5rem)]:hidden rounded-md bg-black/60 p-0.5 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100"
      >
        {#if !own}
          <IconButton
            icon="volume"
            label="Stream volume"
            size="sm"
            aria-haspopup="menu"
            onclick={(e) => screenMenu(e, id, owner, true)}
          />
        {/if}
        {#if canPopOut && !own}
          <IconButton
            icon="pop-out"
            label="Open in new window"
            size="sm"
            onclick={() => popouts.open(id, owner)}
          />
        {/if}
        {#if onfill}
          <IconButton
            icon={filled ? "minimize" : "maximize"}
            label={filled ? "Exit full screen" : "Full screen"}
            size="sm"
            onclick={onfill}
          />
        {/if}
        {#if own}
          <IconButton
            icon="screen-share-off"
            label="Stop sharing"
            tone="bad"
            size="sm"
            onclick={stop}
          />
        {:else}
          <IconButton
            icon="eye-off"
            label="Stop watching"
            size="sm"
            onclick={() => call.unwatch(id)}
          />
        {/if}
      </div>
    {/if}
  {:else}
    {#if looking && !live}
      <Waiting below />
    {/if}
    <button
      type="button"
      class="absolute inset-0 rounded-[inherit] focus-visible:outline-offset-[-2px]"
      aria-label="Watch: {name}"
      data-screen={onfill && id}
      onfocus={(e) => e.currentTarget.matches(":focus-visible") && arrive()}
      onblur={leave}
      onclick={(e) => {
        call.watch(id);
        if (small) onpick?.(e);
      }}
    ></button>
  {/if}

  {#if looking && !small}
    <span
      aria-hidden="true"
      class="pointer-events-none absolute right-1 bottom-1 rounded-md bg-black/55 px-1.5 text-[0.78rem] leading-5 [@container_(max-width:20rem)]:hidden"
      transition:fade={{ duration: 150 }}
    >
      Click to watch
    </span>
  {/if}
  <Beside
    {owner}
    label={small ? app.nameOf(owner, app.callServer) : name}
    here={looking || watching}
    seen={own ||
      popouts.has(id) ||
      (live && (looking || watching)) ||
      (!!before && stream === before)}
    {side}
    class={filled && (own || watching) ? "opacity-0 group-hover:opacity-100" : ""}
  />
</div>
