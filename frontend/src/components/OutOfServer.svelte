<script lang="ts">
  import { leave } from "../lib/menus";
  import type { Server } from "../lib/types";
  import Button from "./ui/Button.svelte";
  import ServerIcon from "./ui/ServerIcon.svelte";

  let { server }: { server: Server } = $props();
</script>

<!-- For a server that the owner removed us from, or that only a newer invite leads to. -->
<div class="m-auto flex max-w-sm min-w-0 flex-col items-center gap-4 p-4 text-center">
  <ServerIcon {server} size="min(4.5rem, 18vh)" />
  <div class="w-full text-balance break-words">
    {#if server.out === "removed"}
      <h1 class="text-[1.3rem] font-bold">You were removed from {server.name}</h1>
      <p class="mt-1 text-gray-300">
        Your copy of its messages was deleted. To come back, ask the owner for a new invite.
      </p>
    {:else}
      <h1 class="text-[1.3rem] font-bold">You need a new invite to {server.name}</h1>
      <p class="mt-1 text-gray-300">Old ones stopped working. Ask someone in the server.</p>
    {/if}
  </div>
  <Button look="glass" onclick={() => leave(server)}>Remove from sidebar</Button>
</div>
