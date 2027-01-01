<script lang="ts">
  import { call } from "../../lib/services";
  import type { Share } from "../../lib/types";
  import Icon from "./Icon.svelte";

  type Props = {
    /** A person's key. */
    id: string;
    /** What of theirs gets louder. */
    of: Share["kind"];
    /** Only an icon, until the pointer or the keyboard gets there. */
    folded?: boolean;
  };
  let { id, of, folded = false }: Props = $props();
  const name = $derived(of === "screen" ? "Stream volume" : "Volume");
  const percent = $derived(Math.round(call.volume(id, of) * 100));
</script>

{#snippet slider(look: string, label?: string)}
  <input
    type="range"
    min="0"
    max="200"
    step="5"
    value={percent}
    aria-label={label}
    aria-valuetext="{percent}%"
    oninput={(e) => call.setVolume(id, of, e.currentTarget.valueAsNumber / 100)}
    ondblclick={() => call.setVolume(id, of, 1)}
    class="accent-gray-200 outline-none {look}"
  />
{/snippet}

{#if folded}
  <!-- It stays open while someone drags the slider, wherever the pointer is. -->
  <label
    class="group/volume flex h-8 items-center rounded-md bg-black/60 text-gray-200 over:text-white has-focus-visible:text-white"
  >
    <span
      class="flex w-0 overflow-clip transition-[width] group-active/volume:w-26 group-over/volume:w-26 group-has-focus-visible/volume:w-26"
    >
      {@render slider("ml-2 w-24 shrink-0", name)}
    </span>
    <span class="flex size-8 shrink-0 items-center justify-center"><Icon name="volume" /></span>
  </label>
{:else}
  <!-- The whole row shows the focus, like the other items of a menu. -->
  <label
    class="block rounded-md px-2 py-1.5 text-[0.85rem] text-gray-300 has-focus-visible:bg-lift"
  >
    <span class="flex justify-between">
      {name}
      <span class="tabular-nums">{percent}%</span>
    </span>
    {@render slider("mt-1 w-full")}
  </label>
{/if}
