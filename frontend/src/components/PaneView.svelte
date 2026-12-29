<script lang="ts">
  import { app, type Pane } from "../lib/app.svelte";
  import { providePane } from "../lib/pane";
  import { MIN } from "../lib/split.svelte";
  import CallStage from "./call/CallStage.svelte";
  import MiniPlayer from "./call/MiniPlayer.svelte";
  import ChatView from "./chat/ChatView.svelte";
  import NoServers from "./NoServers.svelte";
  import OutOfServer from "./OutOfServer.svelte";
  import ServerPage from "./server/ServerPage.svelte";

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
  {:else if pane.server && !pane.server.out}
    {#key pane.serverId}<ServerPage server={pane.server} />{/key}
  {:else}
    <div class="surface flex min-h-0 flex-1 overflow-y-auto">
      {#if pane.server}<OutOfServer server={pane.server} />{:else}<NoServers />{/if}
    </div>
  {/if}
  {#if app.miniPane === pane}<MiniPlayer />{/if}
</div>
