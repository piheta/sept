<script lang="ts">
  import type { Inline } from "../../lib/markdown";
  import Inlines from "./Inlines.svelte";

  let { nodes }: { nodes: Inline[] } = $props();
  let shown = $state(false);
</script>

{#if shown}
  <span class="rounded-sm bg-white/10 px-0.5"><Inlines {nodes} /></span>
{:else}
  <button
    type="button"
    class="rounded-sm bg-gray-500/70 px-0.5 align-baseline text-transparent hover:bg-gray-500"
    aria-label="Show spoiler"
    onclick={() => (shown = true)}
  >
    <span class="pointer-events-none" aria-hidden="true" inert><Inlines {nodes} /></span>
  </button>
{/if}
