<script lang="ts">
  let { class: className = "" }: { class?: string } = $props();
</script>

<!-- Dark, with a light edge below, so it looks pressed into the window. That can't be read on
     the solid colour, which is too dark for it. -->
<span
  aria-hidden="true"
  class="pointer-events-none flex items-center font-mono text-[0.8125rem] leading-none font-bold tracking-[-0.02em] text-black/85 [text-shadow:0_1px_0_rgb(255_255_255/0.28)] in-[.solid]:text-white/35 in-[.solid]:[text-shadow:0_-1px_0_rgb(0_0_0/0.5)] select-none {className}"
>
  // sept
</span>
