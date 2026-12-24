<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { letBackIn } from "../../lib/menus";
  import type { Member, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";
  import RemoveMember from "./RemoveMember.svelte";

  let { server, onclose }: { server: Server; onclose: () => void } = $props();

  // They come by name. Only the owner gets to see this, and comes first.
  const members = $derived([...server.members].sort((a, b) => Number(b.owner) - Number(a.owner)));
  /** Who we are asking about, on top of the list. */
  let removing = $state("");
  let busy = $state(false);

  async function back(key: string) {
    busy = true;
    await letBackIn(server, key);
    busy = false;
  }
</script>

{#snippet list(people: Member[], label: string, act: (key: string) => void)}
  <ul>
    {#each people as { key, owner } (key)}
      {const name = $derived(app.nameOf(key, server))}
      <li class="flex h-9 items-center pr-1 pl-2.5">
        <Avatar id={key} size="1.5rem" class="mr-2" />
        <span class="truncate">{name}</span>
        {#if owner}
          <span class="ml-1.5 text-[0.8rem] text-gray-400">you</span>
        {:else}
          <Button
            small
            class="ml-auto"
            disabled={busy}
            aria-label="{label}: {name}"
            onclick={() => act(key)}
          >
            {label}
          </Button>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

<Modal title="Members of {server.name}" {onclose}>
  <div
    class="scroll-thin max-h-[min(24rem,calc(100vh-6.5rem))] overflow-y-auto rounded-md bg-field py-1 text-[0.92rem]"
  >
    {@render list(members, "Remove", (key) => (removing = key))}
    {#if server.removed.length}
      <h3 class="mt-2 px-2.5 text-[0.84rem] leading-6 font-semibold text-gray-400">Removed</h3>
      {@render list(server.removed, "Let back in", back)}
    {/if}
  </div>
</Modal>
{#if removing}
  <RemoveMember {server} person={removing} onclose={() => (removing = "")} />
{/if}
