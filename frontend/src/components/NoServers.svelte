<script lang="ts">
  import { app } from "../lib/app.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import Button from "./ui/Button.svelte";
</script>

<div class="m-auto flex max-w-sm flex-col items-center gap-4 p-4 text-center">
  <!-- The first setup ends here, with this picture. -->
  {#if app.me}<span data-own-picture><Avatar id={app.me.key} size="min(4.5rem, 18vh)" /></span>{/if}
  <div>
    <h1 class="text-[1.3rem] font-bold">Hi {app.me?.name}</h1>
    <p class="mt-1 text-gray-300">Start a server for your friends, or join one with an invite.</p>
  </div>
  <div class="flex gap-2">
    <Button
      look="main"
      icon="plus"
      onclick={() => (app.dialog = { kind: "add-server", tab: "create" })}
    >
      Create a server
    </Button>
    <Button onclick={() => (app.dialog = { kind: "add-server", tab: "join" })}>
      I have an invite
    </Button>
  </div>
</div>
