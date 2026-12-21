<script lang="ts">
  import { split } from "../lib/split.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import Icon from "./ui/Icon.svelte";
</script>

<!-- What is dragged out of the sidebar, under the pointer. -->
{#if split.drag}
  {const look = split.drag.look}
  <div
    class="pointer-events-none fixed top-0 left-0 z-50"
    style:transform="translate({split.x - 14}px, {split.y - 15}px)"
    aria-hidden="true"
  >
    <div
      class="flex max-w-56 animate-appear items-center gap-2 rounded-md bg-raised py-1 pr-2.5 pl-1.5 text-[0.9rem] shadow-xl ring-1 shadow-black/40 ring-white/10"
    >
      {#if look.person}
        <Avatar id={look.person} size="1.5rem" />
      {:else if look.icon}
        <span class="flex size-6 shrink-0 items-center justify-center">
          <Icon name={look.icon} class="text-gray-400" />
        </span>
      {/if}
      <span class="truncate">{look.name}</span>
    </div>
  </div>
{/if}
