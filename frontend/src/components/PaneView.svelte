<script lang="ts">
  import type { Pane } from "../lib/app.svelte";
  import { providePane } from "../lib/pane";
  import { MIN } from "../lib/split.svelte";
  import CallStage from "./call/CallStage.svelte";
  import ChatView from "./chat/ChatView.svelte";
  import NoServers from "./NoServers.svelte";
  import OutOfServer from "./OutOfServer.svelte";

  let { pane }: { pane: Pane } = $props();

  // Each pane has its own view, so reading `pane` once is intended.
  // svelte-ignore state_referenced_locally
  providePane(pane);
</script>

<!-- Never narrower than a pane gets: while one slides in or out, its edge cuts it off. -->
<div class="relative flex flex-1 flex-col" style:min-width="{MIN}px">
  {#if pane.server && pane.channel}
    {#if pane.chat}
      {#key pane.chat}
        <ChatView chat={pane.chat} server={pane.server} channel={pane.channel} />
      {/key}
    {:else}
      <CallStage server={pane.server} channel={pane.channel} />
    {/if}
  {:else}
    <div class="surface flex min-h-0 flex-1 overflow-y-auto">
      {#if pane.server?.out}
        <OutOfServer server={pane.server} />
      {:else if pane.server}
        <p class="m-auto max-w-sm p-4 text-center text-gray-300">
          This server has no channels yet.
        </p>
      {:else}
        <NoServers />
      {/if}
    </div>
  {/if}
</div>
