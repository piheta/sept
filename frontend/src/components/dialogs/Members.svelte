<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";
  import RemoveMember from "./RemoveMember.svelte";

  let { server, onclose }: { server: Server; onclose: () => void } = $props();

  // They come by name. Only the owner gets to see this, and comes first.
  const members = $derived([...server.members].sort((a, b) => Number(b.owner) - Number(a.owner)));
  /** Who we are asking about, on top of the list. */
  let removing = $state("");
</script>

<Modal title="Members of {server.name}" {onclose}>
  <ul
    class="scroll-thin max-h-[min(24rem,calc(100vh-6.5rem))] overflow-y-auto rounded-md bg-field py-1 text-[0.92rem]"
  >
    {#each members as { key, owner } (key)}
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
            aria-label="Remove: {name}"
            onclick={() => (removing = key)}
          >
            Remove
          </Button>
        {/if}
      </li>
    {/each}
  </ul>
</Modal>
{#if removing}
  <RemoveMember {server} person={removing} onclose={() => (removing = "")} />
{/if}
