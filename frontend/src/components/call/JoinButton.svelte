<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Channel, Server } from "../../lib/types";
  import IconButton from "../ui/IconButton.svelte";

  /** Starts or joins the call in a voice channel. The call we're in has its pill instead. */
  let { server, channel }: { server: Server; channel: Channel } = $props();
</script>

<IconButton
  icon="phone"
  label="Join {channel.name}"
  size="lg"
  disabled={!server.online}
  onclick={() => app.joinCall(server.id, channel.id)}
/>
