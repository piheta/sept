<script lang="ts">
  let { unread, mentions }: { unread: number; mentions: number } = $props();
</script>

{#if mentions}
  <span
    class="ml-1.5 shrink-0 rounded bg-bad/20 px-1 text-[0.7rem] leading-4 font-semibold text-rose-200"
    aria-label="{mentions} {mentions === 1 ? 'mention' : 'mentions'}"
  >
    {mentions > 99 ? "99+" : mentions}
  </span>
{:else if unread}
  <span class="ml-1.5 size-1.5 shrink-0 rounded-full bg-gray-300"></span>
  <span class="sr-only">{unread} unread</span>
{/if}
