<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { channelMenu, personMenu } from "../../lib/menus";
  import { tip } from "../../lib/overlay.svelte";
  import { arranged } from "../../lib/arrange.svelte";
  import { unreadOf } from "../../lib/lists";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import ChannelTile from "../ui/ChannelTile.svelte";
  import ServerIcon from "../ui/ServerIcon.svelte";

  let { people }: { people: boolean } = $props();

  const item =
    "relative flex w-full items-center justify-center rounded-lg p-1 hover:bg-hover focus-visible:bg-hover";
</script>

{#snippet line()}<div class="mb-2 ml-2 h-px bg-line"></div>{/snippet}

{#if people}
  {@render line()}
  <ul class="mr-1.5 ml-3.5 pb-3">
    {#each app.people as person (person.key)}
      {const chat = $derived(person.chat)}
      {const selected = $derived(!!chat && app.serverId === chat.id)}
      <li>
        <button
          type="button"
          data-row
          aria-label={person.me
            ? `${person.name}, you`
            : chat?.request
              ? `${person.name}, message request`
              : person.name}
          aria-current={selected ? "page" : undefined}
          class="{item} {selected ? 'bg-panel' : ''}"
          {@attach tip(
            person.me
              ? `${person.name} (you)`
              : chat?.request
                ? `Message request from ${person.name}`
                : person.name,
          )}
          onclick={() => app.openChat(person.key)}
          oncontextmenu={(e) => personMenu(e, person.key)}
        >
          <span class={person.online ? "" : "opacity-50"}><Avatar id={person.key} /></span>
          {#if chat && (unreadOf(chat) || chat.request)}
            <span class="absolute top-0.5 right-0.5 size-2 rounded-full bg-bad"></span>
          {/if}
        </button>
      </li>
    {/each}
  </ul>
{:else}
  {#each app.servers as server, i (server.id)}
    {#if i === 0}{@render line()}{/if}
    <!-- Which server the channels below are from. -->
    <div class="mr-1.5 mb-1.5 ml-3.5 flex justify-center" {@attach tip(server.name)}>
      <ServerIcon {server} size="1.5rem" />
    </div>
    <ul class="mr-1.5 mb-2 ml-3.5" aria-label={server.name} data-channels={server.id}>
      {#each arranged(server) as channel (channel.id)}
        {const selected = $derived(app.serverId === server.id && app.channelId === channel.id)}
        {const joined = $derived(
          call.status !== "idle" && call.server === server.id && call.channel === channel.id,
        )}
        {const count = $derived(
          server.calls.find((c) => c.channel === channel.id)?.participants.length ?? 0,
        )}
        <li data-channel={channel.id}>
          <button
            type="button"
            data-row
            aria-label={channel.name}
            aria-current={selected ? "page" : undefined}
            class="{item} {selected ? 'bg-panel' : ''} {server.online ? '' : 'opacity-60'}"
            {@attach tip(`${channel.name}, ${server.name}${count ? `, ${count} in the call` : ""}`)}
            onclick={() =>
              channel.kind === "voice"
                ? app.joinCall(server.id, channel.id)
                : app.open(server.id, channel.id)}
            oncontextmenu={(e) => channelMenu(e, server, channel)}
          >
            <ChannelTile {channel} {joined} named />
            {#if channel.unread}
              <span
                class="absolute top-0.5 right-0.5 size-2 rounded-full {channel.mentions
                  ? 'bg-bad'
                  : 'bg-gray-300'}"
              ></span>
              <span class="sr-only">{channel.unread} unread</span>
            {/if}
          </button>
        </li>
      {/each}
    </ul>
  {/each}
{/if}
