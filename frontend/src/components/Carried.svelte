<script lang="ts">
  import { split } from "../lib/split.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import Icon from "./ui/Icon.svelte";

  let width = $state(0);
  let height = $state(0);
  let innerWidth = $state(0);
  let innerHeight = $state(0);
  const EDGE = 4;

  /** Outside of our window we can't draw anything. So there it stops at the edge. */
  const x = $derived(Math.max(EDGE, Math.min(split.x - 14, innerWidth - width - EDGE)));
  const y = $derived(Math.max(EDGE, Math.min(split.y - 15, innerHeight - height - EDGE)));
  const leaves = $derived(!!split.target && "window" in split.target);
</script>

<svelte:window bind:innerWidth bind:innerHeight />

<!-- What is dragged out of the sidebar, under the pointer. -->
{#if split.drag}
  {const look = split.drag.look}
  <div
    bind:offsetWidth={width}
    bind:offsetHeight={height}
    class="pointer-events-none fixed top-0 left-0 z-50"
    style:transform={leaves
      ? `translate(${x}px, ${y}px)`
      : `translate(${split.x - 14}px, ${split.y - 15}px)`}
    aria-hidden="true"
  >
    <div
      class="floating flex max-w-72 animate-appear items-center gap-2 rounded-md py-1 pr-2.5 pl-1.5 text-[0.9rem]"
    >
      {#if look.person}
        <Avatar id={look.person} size="1.5rem" />
      {:else if look.icon}
        <span class="flex size-6 shrink-0 items-center justify-center">
          <Icon name={look.icon} class="text-gray-400" />
        </span>
      {/if}
      <span class="truncate">{look.name}</span>
      {#if leaves}
        <span class="flex shrink-0 items-center gap-1.5 text-gray-300">
          <Icon name="window" class="text-accent" /> in its own window
        </span>
      {/if}
    </div>
  </div>
{/if}
