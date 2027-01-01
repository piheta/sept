<script lang="ts">
  import { fade } from "svelte/transition";

  /** The words go below the middle, as people are there. */
  let { below = false }: { below?: boolean } = $props();
</script>

<!--
  Until a screen's picture is there. Mostly that is soon, so nothing shows at first. Then a light
  moves across, and after a few seconds it says what it waits for, if there is room. Screen readers
  say so at once.
-->
<div
  class="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden"
  role="status"
  out:fade={{ duration: 150 }}
>
  <div
    class="absolute inset-0 animate-light bg-linear-100 from-transparent from-25% via-white/20 to-transparent to-75% motion-reduce:hidden"
  ></div>
  <span
    class="relative {below
      ? 'top-[calc(clamp(14px,16cqmin,40px)+0.75rem)]'
      : ''} animate-late rounded-md bg-black/55 px-2 text-[0.88rem] leading-6 whitespace-nowrap text-gray-200 motion-reduce:[animation-delay:500ms] [@container_(max-width:10rem)]:sr-only"
  >
    Waiting for picture
  </span>
</div>
