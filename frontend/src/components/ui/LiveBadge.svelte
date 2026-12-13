<script lang="ts">
  let { count = 0 }: { count?: number } = $props();
</script>

<span
  class="flex shrink-0 items-center gap-1 text-[0.65rem] leading-4 font-semibold tracking-wide whitespace-nowrap text-rose-300"
>
  <span class="size-1.5 rounded-full bg-live" aria-hidden="true"></span>
  {count ? `${count} LIVE` : "LIVE"}
</span>
