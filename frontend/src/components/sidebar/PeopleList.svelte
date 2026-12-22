<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { unreadOf } from "../../lib/lists";
  import { personMenu } from "../../lib/menus";
  import { isMuted } from "../../lib/muted.svelte";
  import { justDropped } from "../../lib/press";
  import { dragPlace } from "../../lib/split.svelte";
  import Avatar from "../ui/Avatar.svelte";
  import Muted from "../ui/Muted.svelte";
  import Marks from "./Marks.svelte";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";

  // Each person is the chat with them: a click opens it. Who talks in a call shows
  // with the call, in the servers tab, not here.
  const groups = $derived(
    [true, false].map((online) => ({
      online,
      people: app.people.filter((p) => p.online === online),
    })),
  );
</script>

{#each groups as { online, people } (online)}
  {#if people.length}
    <Section id={online ? "online" : "offline"} title={online ? "Online" : "Offline"}>
      {#snippet marks(open)}
        <span class="ml-1.5 text-[0.8rem] text-gray-400 tabular-nums">{people.length}</span>
        {#if !open}
          {const unread = $derived(people.reduce((n, p) => n + (p.chat ? unreadOf(p.chat) : 0), 0))}
          <Marks {unread} mentions={unread} />
        {/if}
      {/snippet}
      {#snippet children(open)}
        <ul class="ml-2">
          {#each people as person (person.key)}
            {const chat = $derived(person.chat)}
            {const unread = $derived(chat ? unreadOf(chat) : 0)}
            {const muted = $derived(!!chat && isMuted(chat.id))}
            {const selected = $derived(!!chat && app.serverId === chat.id)}
            {const shown = $derived(!!chat && app.elsewhere(chat.id, chat.channels[0]?.id ?? ""))}
            <!-- A folded section still shows whoever wrote, and the open chats. -->
            {#if open || selected || shown || unread || chat?.request}
              <li>
                <Row
                  {selected}
                  {shown}
                  {muted}
                  aria-label={person.me
                    ? `${person.name}, you`
                    : chat?.request
                      ? `${person.name}, message request`
                      : person.name}
                  onpointerdown={(e) =>
                    dragPlace(e, { person: person.key }, { name: person.name, person: person.key })}
                  onclick={() => !justDropped() && app.openChat(person.key)}
                  oncontextmenu={(e) => personMenu(e, person.key)}
                >
                  <span class="flex min-w-0 items-center {online ? '' : 'opacity-50'}">
                    <Avatar id={person.key} size="1.5rem" class="mr-2" />
                    <span class="truncate {unread || chat?.request ? 'font-medium' : ''}">
                      {person.name}
                    </span>
                    {#if person.me}
                      <span class="ml-1.5 shrink-0 text-[0.8rem] text-gray-400">you</span>
                    {/if}
                  </span>
                  <span class="ml-auto flex shrink-0 items-center pr-1">
                    {#if chat?.request}
                      <span class="ml-1.5 text-[0.7rem] text-gray-400">Request</span>
                    {/if}
                    {#if muted}<Muted />{/if}
                    <Marks {unread} mentions={unread} />
                  </span>
                </Row>
              </li>
            {/if}
          {/each}
        </ul>
      {/snippet}
    </Section>
  {/if}
{/each}
{#if !app.people.length}
  <p class="mt-2 ml-3 text-sm text-gray-400">
    {app.servers.length
      ? "Invite people to a server, and you can write to them here."
      : "People show up once you are in a server."}
  </p>
{/if}
