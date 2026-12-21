<script lang="ts">
  import type { HTMLButtonAttributes } from "svelte/elements";

  let {
    selected = false,
    shown = false,
    class: className = "",
    children,
    ...rest
  }: HTMLButtonAttributes & {
    selected?: boolean;
    /** Open in the other of two panes. */
    shown?: boolean;
  } = $props();
</script>

<button
  type="button"
  data-row
  aria-current={selected ? "page" : undefined}
  class="flex min-h-[34px] w-full min-w-0 items-center rounded-md p-[0.3rem] text-left text-[0.9rem] hover:bg-hover {selected
    ? 'bg-panel hover:bg-panel'
    : shown
      ? 'bg-panel/45'
      : ''} {className}"
  {...rest}
>
  {@render children?.()}
</button>
