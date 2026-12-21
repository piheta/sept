<script lang="ts">
  import { tip } from "../../lib/overlay.svelte";
  import { updates } from "../../lib/updates.svelte";
  import Icon from "../ui/Icon.svelte";

  let { slim = false }: { slim?: boolean } = $props();
</script>

{#if updates.label}
  <button
    type="button"
    aria-label={updates.label}
    disabled={updates.status?.stage === "downloading"}
    class="mt-1 mb-2 ml-2 flex h-8 shrink-0 items-center gap-2 rounded-md bg-white/12 text-[0.9rem] shadow-[var(--edge)] transition-colors enabled:hover:bg-white/18 {slim
      ? 'mr-1.5 justify-center'
      : 'px-2.5'}"
    {@attach slim && tip(updates.label)}
    onclick={() => updates.install()}
  >
    <Icon name="download" />
    {#if !slim}<span class="truncate tabular-nums">{updates.label}</span>{/if}
  </button>
{/if}
