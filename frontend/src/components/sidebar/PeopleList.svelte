<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { personMenu } from "../../lib/menus";
  import { tip } from "../../lib/overlay.svelte";
  import { membersOf } from "../../lib/lists";
  import { call } from "../../lib/services";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";

  const groups = $derived(
    [true, false].map((online) => ({
      online,
      members: membersOf(app.server).filter((m) => m.online === online),
    })),
  );
  const talking = $derived(
    new Set(app.callPeople.filter((p) => call.speaking[p.session]).map((p) => p.key)),
  );
</script>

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
                  onclick={(e) => personMenu(e, member.key)}
                  oncontextmenu={(e) => personMenu(e, member.key)}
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
{#if !app.server}
  <p class="mt-2 ml-3 text-sm text-gray-400">People show up once you are in a server.</p>
{/if}
