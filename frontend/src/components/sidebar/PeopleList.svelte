<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { personMenu } from "../../lib/menus";
  import { tip } from "../../lib/overlay.svelte";
  import { membersOf, peerOf, unreadOf } from "../../lib/lists";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";
  import Marks from "./Marks.svelte";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";

  /** Chats with something in them, and the one that is open. */
  const chats = $derived(app.chats.filter((c) => c.latest || c.id === app.serverId));

  const groups = $derived(
    [true, false].map((online) => ({
      online,
      members: membersOf(app.peopleServer).filter((m) => m.online === online),
    })),
  );
  const talking = $derived(
    new Set(app.callPeople.filter((p) => call.speaking[p.session]).map((p) => p.key)),
  );
</script>

{#if chats.length}
  <Section id="messages" title="Messages">
    {#snippet marks(open)}
      {#if !open}
        {const unread = $derived(chats.reduce((n, c) => n + unreadOf(c), 0))}
        <Marks {unread} mentions={unread} />
      {/if}
    {/snippet}
    {#snippet children(open)}
      <ul class="ml-2">
        {#each chats as chat (chat.id)}
          {const selected = $derived(app.serverId === chat.id)}
          {const unread = $derived(unreadOf(chat))}
          {const peer = $derived(peerOf(chat))}
          {#if open || selected || unread || chat.request}
            <li>
              <Row
                {selected}
                onclick={() => app.openChatById(chat.id)}
                oncontextmenu={(e) => personMenu(e, chat.peer, chat)}
              >
                <Avatar
                  id={chat.peer}
                  size="1.5rem"
                  class="mr-2 {peer?.online ? '' : 'opacity-50'}"
                  speaking={talking.has(chat.peer)}
                />
                <span class="truncate {unread || chat.request ? 'font-medium' : ''}">
                  {peer?.name ?? "Someone"}
                </span>
                <span class="ml-auto flex shrink-0 items-center pr-1">
                  {#if chat.request}
                    <span class="ml-1.5 text-[0.7rem] text-gray-400">Request</span>
                  {/if}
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

{#each groups as { online, members } (online)}
  {#if members.length}
    <Section id={online ? "online" : "offline"} title={online ? "Online" : "Offline"}>
      {#snippet marks()}
        <span class="ml-1.5 text-[0.8rem] text-gray-400 tabular-nums">{members.length}</span>
      {/snippet}
      {#snippet children(open)}
        {#if open}
          <ul class="ml-2">
            {#each members as member (member.key)}
              <li>
                <Row
                  class={online ? "" : "opacity-50"}
                  aria-haspopup="menu"
                  onclick={(e) => personMenu(e, member.key, app.peopleServer)}
                  oncontextmenu={(e) => personMenu(e, member.key, app.peopleServer)}
                >
                  <Avatar
                    id={member.key}
                    size="1.5rem"
                    class="mr-2"
                    speaking={talking.has(member.key)}
                  />
                  <span class="truncate">{member.name}</span>
                  {#if member.owner}
                    <span class="ml-auto pr-1 text-gray-500" {@attach tip("Created this server")}>
                      <Icon name="crown" size="0.85em" />
                    </span>
                  {/if}
                </Row>
              </li>
            {/each}
          </ul>
        {/if}
      {/snippet}
    </Section>
  {/if}
{/each}
{#if !app.peopleServer}
  <p class="mt-2 ml-3 text-sm text-gray-400">People show up once you are in a server.</p>
{/if}
