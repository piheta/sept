<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { personMenu } from "../../lib/menus";
  import { call } from "../../lib/services";
  import type { Participant, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";

  let { server, people }: { server: Server; people: Participant[] } = $props();
</script>

<ul class="pb-1 pl-8">
  {#each people as person (person.session)}
    {const speaking = $derived(!!call.speaking[person.session])}
    <li>
      <button
        type="button"
        data-row
        class="flex h-6.5 w-full items-center rounded-md px-[0.3rem] text-left text-[0.82rem] hover:bg-hover {speaking
          ? 'text-white'
          : 'text-gray-400'}"
        aria-haspopup="menu"
        onclick={(e) => personMenu(e, person.key, server)}
        oncontextmenu={(e) => personMenu(e, person.key, server)}
      >
        <Avatar id={person.key} size="1.125rem" class="mr-2" {speaking} />
        <span class="truncate">{app.nameOf(person.key, server)}</span>
        <span class="ml-auto flex shrink-0 items-center gap-1 pr-1 pl-1.5 text-gray-400">
          {#if person.deafened}
            <Icon name="headphones-off" /><span class="sr-only">Deafened</span>
          {:else if person.muted}
            <Icon name="mic-off" /><span class="sr-only">Muted</span>
          {/if}
          {#if person.shares.some((s) => s.kind === "camera")}
            <Icon name="video" /><span class="sr-only">Camera on</span>
          {/if}
          {#if person.shares.some((s) => s.kind === "screen")}
            <Icon name="monitor" class="text-bad" /><span class="sr-only">Sharing a screen</span>
          {/if}
        </span>
      </button>
    </li>
  {/each}
</ul>
