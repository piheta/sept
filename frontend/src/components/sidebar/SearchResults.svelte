<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { plain } from "../../lib/markdown";
  import { personMenu } from "../../lib/menus";
  import { isMuted, unreadIn } from "../../lib/muted.svelte";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import { stamp } from "../../lib/time";
  import type { Channel, Message, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";
  import Muted from "../ui/Muted.svelte";
  import Marks from "./Marks.svelte";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";

  const query = $derived(app.query.trim());
  const words = $derived(query.toLowerCase().split(/\s+/).filter(Boolean));

  /** Every word must appear in the channel or server name. Best match first. */
  const servers = $derived.by(() => {
    const score = (server: Server, channel: Channel) =>
      (channel.name.toLowerCase().startsWith(words[0]) ? 8 : 0) +
      (channel.mentions ? 4 : 0) +
      (unreadIn(server, channel) ? 2 : 0) +
      (server.id === app.serverId ? 3 : 0);
    return app.servers
      .map((server) => {
        const channels = server.channels
          .filter((c) => words.every((w) => `${c.name} ${server.name}`.toLowerCase().includes(w)))
          .map((channel) => ({ channel, score: score(server, channel) }))
          .sort((a, b) => b.score - a.score);
        return { server, channels, best: channels[0]?.score ?? -1 };
      })
      .filter((s) => s.channels.length)
      .sort((a, b) => b.best - a.best);
  });

  const people = $derived(
    app.people.filter((p) => words.every((w) => p.name.toLowerCase().includes(w))),
  );

  let messages = $state.raw<Message[]>([]);
  let searching = $state(false);
  let failed = $state("");

  $effect(() => {
    const id = app.serverId;
    const text = query;
    messages = [];
    failed = "";
    const enough = !!id && text.length > 1;
    searching = enough;
    if (!enough) return;
    let stale = false;
    const timer = setTimeout(async () => {
      try {
        const found = await backend.search(id, text);
        if (!stale) messages = found;
      } catch (err) {
        if (!stale) failed = reason(err);
      } finally {
        if (!stale) searching = false;
      }
    }, 150);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  });

  /** Splits around the match, so it can be marked without building HTML. */
  function parts(text: string): [string, string, string] {
    const line = plain(text);
    const at = line.toLowerCase().indexOf(query.toLowerCase());
    if (at === -1) return [line, "", ""];
    const from = Math.max(0, at - 24);
    const end = at + query.length;
    return [(from ? "…" : "") + line.slice(from, at), line.slice(at, end), line.slice(end)];
  }
</script>

{#each servers as { server, channels } (server.id)}
  <Section id="found-{server.id}" title={server.name}>
    {#snippet children(open)}
      {#if open}
        <ul class="ml-2">
          {#each channels as { channel } (channel.id)}
            {const muted = $derived(channel.kind === "text" && isMuted(server.id, channel.id))}
            <li>
              <!-- A voice channel is only shown: joining stays a deliberate click. -->
              <Row
                {muted}
                onclick={() => {
                  app.open(server.id, channel.id);
                  app.query = "";
                }}
              >
                <span
                  class="mr-2 flex size-6 shrink-0 items-center justify-center {muted
                    ? ''
                    : 'text-gray-400'}"
                >
                  <Icon name={channel.kind === "text" ? "hash" : "volume"} />
                </span>
                <span class="truncate">{channel.name}</span>
                <span class="ml-auto flex shrink-0 items-center pr-1">
                  {#if muted}<Muted />{/if}
                  <Marks unread={unreadIn(server, channel)} mentions={channel.mentions} />
                </span>
              </Row>
            </li>
          {/each}
        </ul>
      {/if}
    {/snippet}
  </Section>
{/each}

{#if people.length}
  <Section id="found-people" title="People">
    {#snippet children(open)}
      {#if open}
        <ul class="ml-2">
          {#each people as person (person.key)}
            <li>
              <Row
                class={person.online ? "" : "opacity-50"}
                onclick={() => {
                  void app.openChat(person.key);
                  app.query = "";
                }}
                oncontextmenu={(e) => personMenu(e, person.key)}
              >
                <Avatar id={person.key} size="1.5rem" class="mr-2" />
                <span class="truncate">{person.name}</span>
              </Row>
            </li>
          {/each}
        </ul>
      {/if}
    {/snippet}
  </Section>
{/if}

{#if messages.length}
  <Section id="found-messages" title="Messages">
    {#snippet marks()}
      <span class="ml-1.5 text-[0.8rem] text-gray-400 tabular-nums">{messages.length}</span>
    {/snippet}
    {#snippet children(open)}
      {#if open}
        <ul class="ml-2">
          {#each messages as message (message.id)}
            {const [before, match, after] = $derived(parts(message.text))}
            <li>
              <Row class="!items-start" onclick={() => app.jump(app.serverId, message)}>
                <Avatar id={message.key} size="1.5rem" class="mr-2" />
                <span class="min-w-0 flex-1">
                  <span class="flex items-baseline gap-1.5 leading-6">
                    <span class="truncate">{message.name}</span>
                    <span class="ml-auto shrink-0 text-[0.7rem] text-gray-400">
                      {stamp(message.sentAt)}
                    </span>
                  </span>
                  <span class="line-clamp-2 text-[0.8rem] break-words text-gray-400">
                    {before}<mark class="bg-transparent text-white">{match}</mark>{after}
                  </span>
                </span>
              </Row>
            </li>
          {/each}
        </ul>
      {/if}
    {/snippet}
  </Section>
{/if}

<p class="mt-1 mb-3 ml-4 text-sm text-gray-400" role="status">
  {#if failed}
    <span class="text-bad">{failed}</span>
  {:else if searching}
    <span class="sr-only">Searching</span>
  {:else if !servers.length && !people.length && !messages.length}
    Nothing found
  {/if}
</p>
