<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { channelMenu, personMenu, serverMenu } from "../../lib/menus";
  import { tip } from "../../lib/overlay.svelte";
  import { arranged } from "../../lib/arrange.svelte";
  import { unreadOf } from "../../lib/lists";
  import { isMuted, unreadIn } from "../../lib/muted.svelte";
  import { justDropped } from "../../lib/press";
  import { dragPlace } from "../../lib/split.svelte";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import ChannelTile from "../ui/ChannelTile.svelte";
  import Icon from "../ui/Icon.svelte";
  import ServerIcon from "../ui/ServerIcon.svelte";

  let { people }: { people: boolean } = $props();

  const item =
    "relative flex w-full items-center justify-center rounded-lg p-1 hover:bg-hover focus-visible:bg-hover";
  /** The open channel or chat. */
  const lit = "bg-white/12 shadow-[inset_0_0_0_1px_rgb(255_255_255/0.06)]";
</script>

{#snippet line()}<div class="mb-2 ml-2 h-px bg-line"></div>{/snippet}

{#if people}
  {@render line()}
  <ul class="mr-1.5 ml-3.5 pb-3">
    {#each app.people as person (person.key)}
      {const chat = $derived(person.chat)}
      {const selected = $derived(!!chat && app.serverId === chat.id)}
      {const shown = $derived(!!chat && app.elsewhere(chat.id, chat.channels[0]?.id ?? ""))}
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
          class="{item} {selected ? lit : shown ? 'bg-white/6' : ''}"
          {@attach tip(
            person.me
              ? `${person.name} (you)`
              : chat?.request
                ? `Message request from ${person.name}`
                : person.name,
          )}
          onpointerdown={(e) =>
            dragPlace(e, { person: person.key }, { name: person.name, person: person.key })}
          onclick={() => !justDropped() && app.openChat(person.key)}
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
    {const label = $derived(server.out ? `You aren't in ${server.name} any more` : server.name)}
    {const selected = $derived(app.pane.shows(server.id, ""))}
    <!-- Which server the channels below are from. -->
    <div class="mr-1.5 mb-1.5 ml-3.5 flex justify-center">
      <button
        type="button"
        data-row
        aria-label={label}
        aria-current={selected ? "page" : undefined}
        class="rounded-[max(3px,22%)] {server.out ? 'opacity-70 grayscale' : ''} {selected
          ? 'ring-2 ring-white/80'
          : app.elsewhere(server.id, '')
            ? 'ring-2 ring-white/30'
            : ''}"
        {@attach tip(label)}
        onclick={() => app.open(server.id)}
        oncontextmenu={(e) => serverMenu(e, server)}
      >
        <ServerIcon {server} size="1.5rem" />
      </button>
    </div>
    <ul class="mr-1.5 mb-2 ml-3.5" aria-label={server.name} data-channels={server.id}>
      {#each arranged(server) as channel (channel.id)}
        {const selected = $derived(app.pane.shows(server.id, channel.id))}
        {const shown = $derived(app.elsewhere(server.id, channel.id))}
        {const joined = $derived(
          call.status !== "idle" && call.server === server.id && call.channel === channel.id,
        )}
        {const muted = $derived(channel.kind === "text" && isMuted(server.id, channel.id))}
        {const count = $derived(
          server.calls.find((c) => c.channel === channel.id)?.participants.length ?? 0,
        )}
        <li data-channel={channel.id}>
          <button
            type="button"
            data-row
            aria-label={muted ? `${channel.name}, muted` : channel.name}
            aria-current={selected ? "page" : undefined}
            class="{item} {selected ? lit : shown ? 'bg-white/6' : ''} {server.online
              ? ''
              : 'opacity-60'}"
            {@attach tip(
              `${channel.name}, ${server.name}${count ? `, ${count} in the call` : ""}${muted ? ", muted" : ""}`,
            )}
            onpointerdown={(e) =>
              dragPlace(
                e,
                { server: server.id, channel: channel.id },
                { name: channel.name, icon: channel.kind === "text" ? "hash" : "volume" },
              )}
            onclick={() =>
              justDropped()
                ? undefined
                : channel.kind === "voice"
                  ? app.joinCall(server.id, channel.id)
                  : app.open(server.id, channel.id)}
            oncontextmenu={(e) => channelMenu(e, server, channel)}
          >
            <ChannelTile {channel} {joined} {muted} />
            {#if unreadIn(server, channel)}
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
