<script lang="ts">
  import type { Channel } from "../../lib/types";
  import Icon from "./Icon.svelte";

  type Props = { channel: Channel; joined?: boolean; named?: boolean };
  let { channel, joined = false, named = false }: Props = $props();
</script>

<!-- Channels have no picture, so this stands where a person's would. -->
<span
  class="flex size-10 shrink-0 flex-col items-center justify-center rounded-md bg-gray-900/60 shadow-xl {joined
    ? 'text-ok'
    : 'text-gray-300'}"
>
  <Icon name={channel.kind === "text" ? "hash" : "volume"} size={named ? "1rem" : "1.25rem"} />
  {#if named}
    <span class="w-full truncate px-0.5 text-center text-[0.58rem] leading-3" aria-hidden="true">
      {channel.name}
    </span>
  {/if}
</span>
