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
    class="floating absolute top-2.5 right-2 z-20 flex h-9 animate-appear items-center gap-0.5 rounded-full p-0.5 short:top-1 @max-sm:gap-0 @max-sm:*:w-7"
  >
    <button
      type="button"
      aria-label="Go to {place}"
      class="mr-0.5 flex h-8 min-w-8 items-center justify-center gap-1.5 rounded-full px-2.5 text-[0.85rem] font-medium transition-colors {connected
        ? 'bg-ok/12 text-ok hover:bg-ok/20'
        : 'animate-pulse bg-warn/12 text-warn'}"
      {@attach tip(
        connected ? `In ${place}, ${app.callServer?.name ?? ""}` : `Connecting to ${place}`,
      )}
      onclick={() => app.open(call.server, call.channel)}
    >
      <Icon name="volume" />
      <!-- On screen already, the call needs no name here. -->
      {#if !app.callPane}<span class="max-w-28 truncate @max-xl:hidden">{place}</span>{/if}
    </button>
    <IconButton
      icon={call.muted ? "mic-off" : "mic"}
      label={call.muted ? "Unmute" : "Mute"}
      keys="mod+shift+m"
      tone={call.muted ? "bad" : "plain"}
      corners="full"
      onclick={() => app.toggleMute()}
    />
    <IconButton
      icon={call.deafened ? "headphones-off" : "headphones"}
      label={call.deafened ? "Undeafen" : "Deafen"}
      keys="mod+shift+d"
      tone={call.deafened ? "bad" : "plain"}
      corners="full"
      onclick={() => app.toggleDeafen()}
    />
    <IconButton
      icon={call.camera ? "video" : "video-off"}
      label={call.camera ? "Turn off camera" : "Turn on camera"}
      tone={call.camera ? "ok" : "plain"}
      pressed={call.camera}
      corners="full"
      disabled={call.status !== "connected" && !call.camera}
      onclick={() => app.toggleCamera()}
    />
    <ShareButton size="md" corners="full" />
    <IconButton
      icon="hang-up"
      label="Leave call"
      tone="bad"
      corners="full"
      onclick={() => app.leaveCall()}
    />
  </div>
{/if}
