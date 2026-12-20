<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { channelMenu, personMenu } from "../../lib/menus";
  import { tip } from "../../lib/overlay.svelte";
  import { channelsOf, membersOf, unreadOf } from "../../lib/lists";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import ChannelTile from "../ui/ChannelTile.svelte";

  let { people }: { people: boolean } = $props();

  const item =
    "relative flex w-full items-center justify-center rounded-lg p-1 hover:bg-hover focus-visible:bg-hover";
</script>

{#snippet line()}<div class="mb-2 ml-2 h-px bg-line"></div>{/snippet}

{#if people}
  {const chats = $derived(
    app.chats.filter((c) => c.request || unreadOf(c) || c.id === app.serverId),
  )}
  {#if chats.length}
    {@render line()}
    <ul class="mr-1.5 mb-2 ml-3.5" aria-label="Messages">
      {#each chats as chat (chat.id)}
        {const name = $derived(app.nameOf(chat.peer, chat))}
        {const selected = $derived(app.serverId === chat.id)}
        <li>
          <button
            type="button"
            data-row
            aria-label="Chat with {name}"
            aria-current={selected ? "page" : undefined}
            class="{item} {selected ? 'bg-panel' : ''}"
            {@attach tip(chat.request ? `Message request from ${name}` : name)}
            onclick={() => app.openChatById(chat.id)}
            oncontextmenu={(e) => personMenu(e, chat.peer, chat)}
          >
            <Avatar id={chat.peer} />
            {#if unreadOf(chat) || chat.request}
              <span class="absolute top-0.5 right-0.5 size-2 rounded-full bg-bad"></span>
            {/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
  {@render line()}
  <ul class="mr-1.5 ml-3.5 pb-3">
    {#each membersOf(app.peopleServer) as member (member.key)}
      <li>
        <button
          type="button"
          data-row
          aria-label={member.name}
          aria-haspopup="menu"
          class="{item} {member.online ? '' : 'opacity-50'}"
          {@attach tip(member.name)}
          onclick={(e) => personMenu(e, member.key, app.peopleServer)}
          oncontextmenu={(e) => personMenu(e, member.key, app.peopleServer)}
        >
          <Avatar id={member.key} />
        </button>
      </li>
    {/each}
  </ul>
{:else}
  {#each app.servers as server (server.id)}
    {@render line()}
    <ul class="mr-1.5 mb-2 ml-3.5" aria-label={server.name}>
      {#each channelsOf(server) as channel (channel.id)}
        {const selected = $derived(app.serverId === server.id && app.channelId === channel.id)}
        {const joined = $derived(
          call.status !== "idle" && call.server === server.id && call.channel === channel.id,
        )}
        {const count = $derived(
          server.calls.find((c) => c.channel === channel.id)?.participants.length ?? 0,
        )}
        <li>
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
