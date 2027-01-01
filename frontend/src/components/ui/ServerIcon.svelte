<script lang="ts">
  import type { Server } from "../../lib/types";
  import ProfilePicture from "./ProfilePicture.svelte";

  /** A server's icon, or the first letter of its name on a colour of its own. */
  type Props = { server: Pick<Server, "id" | "name" | "icon">; size?: string };
  let { server, size = "1.25rem" }: Props = $props();

  const letter = $derived(Array.from(server.name.trim())[0]?.toUpperCase() ?? "");
  // The same on every device, since it comes from the server's id.
  const hue = $derived(Array.from(server.id).reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7));
</script>

<span
  class="flex shrink-0 items-center justify-center overflow-hidden leading-none font-semibold text-white/90"
  style:width={size}
  style:height={size}
  style:font-size="calc({size} * 0.55)"
  style:border-radius="max(3px, 26%)"
  style:background-color={server.icon ? undefined : `oklch(50% 0.08 ${hue})`}
  aria-hidden="true"
>
  {#if server.icon}<ProfilePicture id={server.icon} />{:else}{letter}{/if}
</span>
