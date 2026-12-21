<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { tip } from "../../lib/overlay.svelte";
  import { call } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import ShareButton from "./ShareButton.svelte";

  /** Its width, so that the header below it can leave room. */
  let { width = $bindable(0) }: { width?: number } = $props();

  const place = $derived(app.callChannel?.name ?? "the call");
  const connected = $derived(call.status === "connected");
</script>

<!-- The call we're in, in the top right of the window, whatever is open below it. -->
{#if call.status !== "idle"}
  <div
    bind:offsetWidth={width}
    role="toolbar"
    aria-label="Call controls"
    class="absolute top-2.5 right-2 z-20 flex h-9 animate-appear items-center gap-0.5 rounded-full bg-raised/90 px-0.5 shadow-lg ring-1 shadow-black/30 ring-white/10 backdrop-blur short:top-1"
  >
    <button
      type="button"
      aria-label="Go to {place}"
      class="flex h-8 items-center gap-1.5 rounded-full px-2.5 text-[0.85rem] hover:bg-lift {connected
        ? 'text-ok'
        : 'animate-pulse text-warn'}"
      {@attach tip(
        connected ? `In ${place}, ${app.callServer?.name ?? ""}` : `Connecting to ${place}`,
      )}
      onclick={() => app.open(call.server, call.channel)}
    >
      <Icon name="volume" />
      <!-- On screen already, the call needs no name here. -->
      {#if !app.callPane}<span class="max-w-28 truncate @max-xl:hidden">{place}</span>{/if}
    </button>
    <span class="mx-0.5 h-4 w-px bg-white/10"></span>
    <IconButton
      icon={call.muted ? "mic-off" : "mic"}
      label={call.muted ? "Unmute" : "Mute"}
      keys="mod+shift+m"
      tone={call.muted ? "bad" : "plain"}
      class="rounded-full"
      onclick={() => app.toggleMute()}
    />
    <IconButton
      icon={call.deafened ? "headphones-off" : "headphones"}
      label={call.deafened ? "Undeafen" : "Deafen"}
      keys="mod+shift+d"
      tone={call.deafened ? "bad" : "plain"}
      class="rounded-full"
      onclick={() => app.toggleDeafen()}
    />
    <ShareButton size="md" class="rounded-full" />
    <IconButton
      icon="hang-up"
      label="Leave call"
      tone="bad"
      class="rounded-full"
      onclick={() => app.leaveCall()}
    />
  </div>
{/if}
