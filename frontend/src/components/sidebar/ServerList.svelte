<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { arranged, dragChannel } from "../../lib/arrange.svelte";
  import { channelMenu, newChannel, serverMenu } from "../../lib/menus";
  import { justDropped } from "../../lib/press";
  import { call } from "../../lib/services";
  import type { Channel, Server } from "../../lib/types";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import ServerIcon from "../ui/ServerIcon.svelte";
  import Marks from "./Marks.svelte";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";
  import VoicePeople from "./VoicePeople.svelte";

  const isOpen = (server: Server, channel: Channel) => app.pane.shows(server.id, channel.id);
  const inCall = (server: Server, channel: Channel) =>
    call.status !== "idle" && call.server === server.id && call.channel === channel.id;

  function select(server: Server, channel: Channel) {
    if (justDropped()) return;
    if (channel.kind === "voice") void app.joinCall(server.id, channel.id);
    else app.open(server.id, channel.id);
  }
</script>

{#each app.servers as server (server.id)}
  <Section
    id={server.id}
    title={server.name}
    dim={!server.online}
    oncontextmenu={(e) => serverMenu(e, server)}
  >
    {#snippet icon()}<ServerIcon {server} />{/snippet}

    {#snippet marks(open)}
      {#if !open}
        <Marks unread={server.channels.reduce((n, c) => n + c.unread, 0)} mentions={0} />
      {/if}
    {/snippet}

    {#snippet actions()}
      <IconButton
        icon={server.owner ? "plus" : "user-plus"}
        label={server.owner ? "New channel" : "Invite people"}
        size="xs"
        onclick={() =>
          server.owner
            ? newChannel(server, "text")
            : (app.dialog = { kind: "invite", server: server.id })}
      />
      <IconButton
        icon="more"
        label="{server.name} options"
        size="xs"
        aria-haspopup="menu"
        onclick={(e) => serverMenu(e, server, true)}
      />
    {/snippet}

    {#snippet children(open)}
      {#if !server.nodeUp}
        <p class="mb-1 ml-4 text-[0.8rem] break-words text-gray-400" role="status">
          {#if server.online}
            The node is down, you're connected directly
          {:else}
            Reconnecting
          {/if}
        </p>
      {/if}
      <ul class="ml-2" data-channels={server.id}>
        {#each arranged(server) as channel (channel.id)}
          {const selected = $derived(isOpen(server, channel))}
          {const shown = $derived(app.elsewhere(server.id, channel.id))}
          {const joined = $derived(inCall(server, channel))}
          {const people = $derived(
            server.calls.find((c) => c.channel === channel.id)?.participants ?? [],
          )}
          {#if open || selected || shown || joined || channel.mentions}
            <!-- While dragged, the row is lifted above the others. See arrange.svelte.ts. -->
            <li
              data-channel={channel.id}
              class="rounded-md transition-[background-color,box-shadow] duration-150 data-lifted:relative data-lifted:z-10 data-lifted:bg-raised data-lifted:shadow-lg data-lifted:ring-1 data-lifted:shadow-black/40 data-lifted:ring-white/10"
            >
              <Row
                {selected}
                {shown}
                onpointerdown={(e) => dragChannel(e, server, channel, open)}
                onclick={() => select(server, channel)}
                oncontextmenu={(e) => channelMenu(e, server, channel)}
              >
                <span class="mr-2 flex size-6 shrink-0 items-center justify-center">
                  <Icon
                    name={channel.kind === "text" ? "hash" : "volume"}
                    class={joined ? "text-ok" : "text-gray-400"}
                  />
                </span>
                <span class="truncate">{channel.name}</span>
                <span class="ml-auto flex shrink-0 items-center pr-1">
                  <Marks unread={channel.unread} mentions={channel.mentions} />
                </span>
              </Row>
              {#if people.length && open}<VoicePeople {server} {people} />{/if}
            </li>
          {/if}
        {/each}
      </ul>
    {/snippet}
  </Section>
{/each}

<button
  type="button"
  data-row
  class="mt-2 mb-3 flex w-full items-center rounded-md pl-3 text-left leading-6 text-gray-400 transition-colors hover:text-white"
  onclick={() => (app.dialog = { kind: "add-server", tab: "create" })}
>
  <Icon name="plus" />
  <span class="ml-1 truncate">Add a server</span>
</button>
