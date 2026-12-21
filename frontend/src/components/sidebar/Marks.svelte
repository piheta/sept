<script lang="ts">
  let { unread, mentions }: { unread: number; mentions: number } = $props();
</script>

{#if mentions}
  <span
    data-mark
    class="ml-1.5 h-4 min-w-4 shrink-0 rounded-full bg-mention px-1 text-center text-[0.656rem] leading-4 font-bold text-white"
    aria-label="{mentions} {mentions === 1 ? 'mention' : 'mentions'}"
  >
    {mentions > 99 ? "99+" : mentions}
  </span>
{:else if unread}
  <span data-mark class="ml-1.5 size-1.5 shrink-0 rounded-full bg-white"></span>
  <span class="sr-only">{unread} unread</span>
{/if}
