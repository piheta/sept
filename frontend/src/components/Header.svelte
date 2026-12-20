<script lang="ts">
  import type { Snippet } from "svelte";
  import { app } from "../lib/app.svelte";
  import { personMenu } from "../lib/menus";
  import { tip } from "../lib/overlay.svelte";
  import { call } from "../lib/services";
  import type { Channel, Server } from "../lib/types";
  import CallControls from "./call/CallControls.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import ChannelTile from "./ui/ChannelTile.svelte";
  import Icon from "./ui/Icon.svelte";
  import IconButton from "./ui/IconButton.svelte";
  import LiveBadge from "./ui/LiveBadge.svelte";

  type Props = {
    title: string;
    server?: Server;
    channel?: Channel;
    /** The key of the other person, in a private chat. */
    person?: string;
    /** Screens shared in this channel. */
    live?: number;
    /** More buttons, after the call's. */
    children?: Snippet;
  };
  let { title, server, channel, person, live = 0, children }: Props = $props();

  const joined = $derived(
    call.status !== "idle" && call.server === server?.id && call.channel === channel?.id,
  );
</script>

<header class="@container drag shrink-0">
  <div class="flex h-14 items-center short:h-11">
    {#if channel}<span class="ml-2"><ChannelTile {channel} {joined} /></span>{/if}
    {#if person}
      <button
        type="button"
        class="no-drag ml-2 rounded-md"
        aria-label="Profile of {title}"
        aria-haspopup="menu"
        onclick={(e) => personMenu(e, person)}
      >
        <Avatar id={person} />
      </button>
    {/if}
    <h1 class="ml-2 truncate px-1 text-[1.25rem] font-medium @max-sm:px-0 @max-sm:text-[1.05rem]">
      {title}
    </h1>
    {#if live}<span class="pl-1.5 @max-sm:hidden"><LiveBadge count={live} /></span>{/if}
    <!-- A call belongs to a server, so private chats leave it out. -->
    {#if call.status !== "idle" && !joined && !person}
      {const place = $derived(app.callChannel?.name ?? "the call")}
      <button
        type="button"
        aria-label="Back to {place}"
        class="no-drag ml-1 flex h-7 items-center justify-center gap-1.5 rounded-md px-1.5 @max-sm:px-1 text-[0.8rem] hover:bg-lift {call.status ===
        'connected'
          ? 'text-ok'
          : 'text-warn'}"
        {@attach tip(`In ${place}, ${app.callServer?.name ?? ""}`)}
        onclick={() => app.open(call.server, call.channel)}
      >
        <Icon name="volume" />
        <span class="max-w-32 truncate @max-md:hidden">{place}</span>
      </button>
    {/if}
    <div class="mr-2 ml-auto flex shrink-0 items-center gap-1">
      <!-- Calls start in voice channels. Elsewhere only a running call shows. -->
      {#if !person}
        <CallControls server={channel?.kind === "voice" ? server : undefined} {channel} />
      {/if}
      {@render children?.()}
    </div>
  </div>
  <div class="mx-2 h-px bg-line"></div>
</header>
{#if call.error}
  <p
    class="mx-2 mt-2 flex shrink-0 items-center gap-2 rounded-md bg-bad/15 py-1 pr-1 pl-2.5 text-[0.88rem] text-rose-100"
    role="alert"
  >
    <Icon name="alert" class="text-bad" />
    <span class="flex-1">{call.error}</span>
    <IconButton icon="x" label="Dismiss" size="sm" onclick={() => call.dismissError()} />
  </p>
{/if}
