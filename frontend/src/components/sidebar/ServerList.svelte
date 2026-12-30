<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { arranged, dragChannel, dragServer } from "../../lib/arrange.svelte";
  import { channelMenu, serverMenu } from "../../lib/menus";
  import { isMuted, unreadIn } from "../../lib/muted.svelte";
  import { tip } from "../../lib/overlay.svelte";
  import { justDropped } from "../../lib/press";
  import { call } from "../../lib/services";
  import type { Channel, Server } from "../../lib/types";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Muted from "../ui/Muted.svelte";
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

<!-- Each person can drag servers into the order they like. See arrange.svelte.ts. -->
<div data-servers>
  {#each app.servers as server (server.id)}
    {const trouble = $derived(
      server.online || server.out
        ? ""
        : server.refused
          ? `The node refused: ${server.refused}`
          : "Reconnecting",
    )}
    <div
      data-server={server.id}
      class="rounded-lg transition-[background-color,box-shadow] duration-150 data-lifted:floating data-lifted:relative data-lifted:z-10"
    >
      <Section
        id={server.id}
        title={server.name}
        dim={!server.online}
        gone={!!server.out}
        muted={isMuted(server.id)}
        selected={app.pane.shows(server.id, "")}
        shown={app.elsewhere(server.id, "")}
        onclick={server.channels.length ? undefined : () => app.open(server.id)}
        oncontextmenu={(e) => serverMenu(e, server)}
        onpointerdown={(e) => dragServer(e, server)}
      >
        {#snippet icon()}<ServerIcon {server} />{/snippet}

        {#snippet marks(open)}
          {#if server.out}<span class="sr-only">You aren't in it any more</span>{/if}
          {#if !open}
            <Marks
              unread={server.channels.reduce((n, c) => n + unreadIn(server, c), 0)}
              mentions={0}
            />
          {/if}
        {/snippet}

        {#snippet actions()}
          {#if server.channels.length}
            <IconButton
              icon="home"
              label="{server.name}'s page"
              size="xs"
              class="mr-1.5 [&>svg]:size-3.5"
              onclick={() => app.open(server.id)}
            />
          {/if}
        {/snippet}

        {#snippet end()}
          {#if trouble}
            <span
              class="mr-2 shrink-0 text-[0.95rem] {server.refused
                ? 'text-amber-200'
                : 'text-gray-400'}"
              {@attach tip(trouble)}
            >
              <Icon name={server.refused ? "alert" : "offline"} />
            </span>
          {/if}
        {/snippet}

        {#snippet children(open)}
          {#if trouble}<p class="sr-only" role="status">{trouble}</p>{/if}
          {#each server.removed.filter((m) => m.online) as { key } (key)}
            <p class="mb-1 ml-4 text-[0.8rem] break-words text-amber-200" role="status">
              {app.nameOf(key, server)} was removed, but still reads along
            </p>
          {/each}
          <ul class="ml-2" data-channels={server.id}>
            {#each arranged(server) as channel (channel.id)}
              {const selected = $derived(isOpen(server, channel))}
              {const shown = $derived(app.elsewhere(server.id, channel.id))}
              {const joined = $derived(inCall(server, channel))}
              {const muted = $derived(channel.kind === "text" && isMuted(server.id, channel.id))}
              {const people = $derived(
                server.calls.find((c) => c.channel === channel.id)?.participants ?? [],
              )}
              {#if open || selected || shown || joined || channel.mentions}
                <!-- While dragged, the row is lifted above the others. See arrange.svelte.ts. -->
                <li
                  data-channel={channel.id}
                  class="rounded-md transition-[background-color,box-shadow] duration-150 data-lifted:floating data-lifted:relative data-lifted:z-10"
                >
                  <Row
                    {selected}
                    {shown}
                    {muted}
                    onpointerdown={(e) => dragChannel(e, server, channel, open)}
                    onclick={() => select(server, channel)}
                    oncontextmenu={(e) => channelMenu(e, server, channel)}
                  >
                    <span class="mr-2 flex size-6 shrink-0 items-center justify-center">
                      <Icon
                        name={channel.kind === "text" ? "hash" : "volume"}
                        class={joined ? "text-ok" : muted ? "" : "text-gray-400"}
                      />
                    </span>
                    <span class="truncate">{channel.name}</span>
                    <span class="ml-auto flex shrink-0 items-center pr-1">
                      {#if muted && !isMuted(server.id)}<Muted />{/if}
                      <Marks unread={unreadIn(server, channel)} mentions={channel.mentions} />
                    </span>
                  </Row>
                  {#if people.length && open}<VoicePeople
                      {server}
                      {channel}
                      {people}
                      {joined}
                    />{/if}
                </li>
              {/if}
            {/each}
          </ul>
        {/snippet}
      </Section>
    </div>
  {/each}
</div>

<!-- Laid out like a server's name, with an empty place for its icon. -->
<button
  type="button"
  data-row
  class="mt-2 mb-3 flex w-full items-center rounded-md pl-3 text-left text-[0.84rem] leading-6 font-semibold text-gray-400 transition-colors hover:text-gray-200"
  onclick={() => (app.dialog = { kind: "add-server", tab: "create" })}
>
  <span
    class="flex size-5 shrink-0 items-center justify-center rounded-[22%] border border-dashed border-current text-[0.75rem]"
  >
    <Icon name="plus" />
  </span>
  <span class="ml-2 truncate">Add a server</span>
</button>
