<script lang="ts">
  import { fade } from "svelte/transition";
  import { app } from "../../lib/app.svelte";
  import { screenMenu } from "../../lib/menus";
  import { canPopOut } from "../../lib/platform";
  import { popouts } from "../../lib/popouts.svelte";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import LiveBadge from "../ui/LiveBadge.svelte";
  import Waiting from "./Waiting.svelte";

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

  const stop = () => app.attempt("Couldn't stop sharing", () => call.stopShare(id));
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="group card relative flex size-full items-center justify-center overflow-hidden bg-black/45 [container-type:size]"
  oncontextmenu={(e) => watching && !own && screenMenu(e, id, owner)}
>
  {#if still && !own && !popouts.has(id) && !(watching && stream && shown === stream)}
    <!-- Blurred, as it's small, and not what is on the screen now. -->
    <img
      src={still.url}
      alt=""
      class="absolute size-full scale-105 object-contain blur-[2.5cqw] brightness-50"
      out:fade={{ duration: 150 }}
    />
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
    {#if stream}
      <!-- Sound is played by the call engine, so volume and deafen apply to it. -->
      <video
        class="size-full object-contain"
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
    {#if !stream || shown !== stream}
      <Waiting />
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
  {:else if small}
    <button
      type="button"
      class="relative flex size-full flex-col items-center justify-center gap-1 pb-4 text-[0.82rem] font-semibold text-white hover:bg-white/5"
      onclick={(e) => {
        call.watch(id);
        onpick?.(e);
      }}
    >
      {#if !still}<Avatar id={owner} size="1.75rem" />{/if}
      Watch
    </button>
  {:else}
    <div
      class="relative flex size-full flex-col items-center justify-center gap-2.5 pb-5 [container-type:size]"
    >
      {#if !still}
        <Avatar
          id={owner}
          size="clamp(2rem, 30cqh, 5rem)"
          class="[@container_(max-height:8.5rem)]:hidden"
        />
      {/if}
      <Button look="glass" icon="eye" onclick={() => call.watch(id)}>Watch</Button>
    </div>
  {/if}

  <span
    class="pointer-events-none absolute bottom-1 left-1 flex max-w-[calc(100%-0.5rem)] items-center gap-1.5 rounded-md bg-black/55 px-1.5 text-[0.78rem] leading-5 {filled
      ? 'opacity-0 group-hover:opacity-100'
      : ''}"
  >
    <LiveBadge />
    <span class="truncate">{small ? app.nameOf(owner, app.callServer) : name}</span>
  </span>
</div>
