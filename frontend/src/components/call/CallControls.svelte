<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { joinMenu } from "../../lib/menus";
  import { call } from "../../lib/services";
  import type { Channel, Server } from "../../lib/types";
  import IconButton from "../ui/IconButton.svelte";
  import ShareButton from "./ShareButton.svelte";

  /** Without a server there is nothing to join, so only a running call shows. */
  let { server, channel }: { server?: Server; channel?: Channel } = $props();

  const active = $derived(call.status !== "idle");
  const rooms = $derived(server?.channels.some((c) => c.kind === "voice"));
</script>

{#if active || server}
  <div
    class="flex shrink-0 items-center gap-1 @max-sm:gap-0"
    role="toolbar"
    aria-label="Call controls"
  >
    {#if active}
      <IconButton
        icon={call.muted ? "mic-off" : "mic"}
        label={call.muted ? "Unmute" : "Mute"}
        keys="mod+shift+m"
        size="lg"
        tone={call.muted ? "bad" : "plain"}
        onclick={() => app.toggleMute()}
      />
      <IconButton
        icon={call.deafened ? "headphones-off" : "headphones"}
        label={call.deafened ? "Undeafen" : "Deafen"}
        keys="mod+shift+d"
        size="lg"
        tone={call.deafened ? "bad" : "plain"}
        onclick={() => app.toggleDeafen()}
      />
    {/if}
    <ShareButton />
    {#if active}
      <IconButton
        icon="hang-up"
        label="Leave call"
        size="lg"
        tone="bad"
        onclick={() => app.leaveCall()}
      />
    {:else if server}
      <IconButton
        icon="headphones"
        label={channel?.kind === "voice" ? `Join ${channel.name}` : "Join a call"}
        size="lg"
        disabled={!server.online || !rooms}
        onclick={(e) =>
          channel?.kind === "voice" ? app.joinCall(server.id, channel.id) : joinMenu(e, server)}
      />
    {/if}
  </div>
{/if}
