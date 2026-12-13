<script lang="ts">
  import { emotes } from "../../lib/emotes";

  let { value, size = "1.1rem" }: { value: string; size?: string } = $props();
  const url = $derived(emotes.get(value));
</script>

{#if url}
  <img src={url} alt="" class="object-contain" style:height={size} style:min-width={size} />
{:else}
  <span class="leading-none" style:font-size={size} aria-hidden="true">{value}</span>
{/if}
