<script lang="ts">
  import type { HTMLButtonAttributes } from "svelte/elements";

  let {
    selected = false,
    class: className = "",
    children,
    ...rest
  }: HTMLButtonAttributes & { selected?: boolean } = $props();
</script>

<button
  type="button"
  data-row
  aria-current={selected ? "page" : undefined}
  class="flex min-h-[34px] w-full min-w-0 items-center rounded-md p-[0.3rem] text-left text-[0.9rem] hover:bg-hover {selected
    ? 'bg-panel hover:bg-panel'
    : ''} {className}"
  {...rest}
>
  {@render children?.()}
</button>
