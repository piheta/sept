<script lang="ts">
  import type { Snippet } from "svelte";
  import { app } from "../lib/app.svelte";
  import { personMenu } from "../lib/menus";
  import { inPane } from "../lib/pane";
  import { call } from "../lib/services";
  import type { Channel, Server } from "../lib/types";
  import JoinButton from "./call/JoinButton.svelte";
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
  const pane = inPane();
  /** Of two panes, the one with the call says what went wrong with it, or else the active one. */
  const errorHere = $derived(!pane || (app.callPane ?? app.pane) === pane);
  /** The header under the call's pill, which leaves room for it. */
  const atRight = $derived(!pane || app.shown.at(-1) === pane);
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
        onclick={(e) => personMenu(e, person, server, pane)}
      >
        <Avatar id={person} />
      </button>
    {/if}
    <h1 class="ml-2 truncate px-1 text-[1.25rem] font-medium @max-sm:px-0 @max-sm:text-[1.05rem]">
      {title}
    </h1>
    {#if live}<span class="pl-1.5 @max-sm:hidden"><LiveBadge count={live} /></span>{/if}
    <div class="mr-2 ml-auto flex shrink-0 items-center gap-1 {atRight ? 'pr-(--pill)' : ''}">
      <!-- Calls start in voice channels. The call we're in has its pill in the top right. -->
      {#if server && channel?.kind === "voice" && call.status === "idle"}
        <JoinButton {server} {channel} />
      {/if}
      {@render children?.()}
    </div>
  </div>
  <div class="mx-2 h-px bg-line"></div>
</header>
{#if call.error && errorHere}
  <p
    class="mx-2 mt-2 flex shrink-0 items-center gap-2 rounded-md bg-bad/15 py-1 pr-1 pl-2.5 text-[0.88rem] text-rose-100"
    role="alert"
  >
    <Icon name="alert" class="text-bad" />
    <span class="flex-1">{call.error}</span>
    <IconButton icon="x" label="Dismiss" size="sm" onclick={() => call.dismissError()} />
  </p>
{/if}
