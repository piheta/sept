<script lang="ts">
  import type { Snippet } from "svelte";
  import { app } from "../lib/app.svelte";
  import { personMenu } from "../lib/menus";
  import { tip } from "../lib/overlay.svelte";
  import { inPane } from "../lib/pane";
  import { call } from "../lib/services";
  import type { Channel, Server } from "../lib/types";
  import CallError from "./call/CallError.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import Icon from "./ui/Icon.svelte";
  import LiveBadge from "./ui/LiveBadge.svelte";
  import ServerIcon from "./ui/ServerIcon.svelte";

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
  /** The header under the call's pill, which leaves room for it. */
  const atRight = $derived(!pane || app.shown.at(-1) === pane);
</script>

<header class="@container drag shrink-0">
  <div class="flex h-14 items-center short:h-11">
    {#if server && channel}
      <button
        type="button"
        class="no-drag ml-2.5 shrink-0 rounded-lg p-1 transition-colors hover:bg-hover"
        aria-label="{server.name}'s page"
        {@attach tip(server.name)}
        onclick={() => app.open(server.id)}
      >
        <ServerIcon {server} size="1.75rem" />
      </button>
      <Icon
        name={channel.kind === "text" ? "hash" : "volume"}
        size="1.25rem"
        class="ml-2 {joined ? 'text-ok' : 'text-gray-300'}"
      />
    {/if}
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
    <h1
      class="truncate text-[1.15rem] font-semibold @max-sm:text-[1.05rem] {channel
        ? 'ml-1.5 pr-1'
        : 'ml-2 px-1 @max-sm:px-0'}"
    >
      {title}
    </h1>
    {#if live}<span class="pl-1.5 @max-sm:hidden"><LiveBadge count={live} /></span>{/if}
    <div class="mr-2 ml-auto flex shrink-0 items-center gap-1 {atRight ? 'pr-(--pill)' : ''}">
      {@render children?.()}
    </div>
  </div>
</header>
<CallError />
