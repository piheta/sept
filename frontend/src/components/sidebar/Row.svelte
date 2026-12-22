<script lang="ts">
  import type { HTMLButtonAttributes } from "svelte/elements";

  let {
    selected = false,
    shown = false,
    muted = false,
    class: className = "",
    children,
    ...rest
  }: HTMLButtonAttributes & {
    selected?: boolean;
    /** Open in the other of two panes. */
    shown?: boolean;
    /** Stays grey, also with a mark. */
    muted?: boolean;
  } = $props();

  const marked = "has-data-mark:font-semibold has-data-mark:text-white";
  const look = $derived.by(() => {
    if (selected)
      return `${marked} bg-white/12 font-semibold text-white shadow-[inset_0_0_0_1px_rgb(255_255_255/0.06)] [&>span:first-child>svg]:text-accent [&>svg:first-child]:text-accent`;
    if (muted) return `text-muted ${shown ? "bg-white/6" : "hover:bg-hover"}`;
    return `${marked} ${shown ? "bg-white/6 text-white/88" : "text-white/62 hover:bg-hover hover:text-white/88"}`;
  });
</script>

<button
  type="button"
  data-row
  aria-current={selected ? "page" : undefined}
  class="flex min-h-[34px] w-full min-w-0 items-center rounded-md p-[0.3rem] text-left text-[0.9rem] focus-visible:outline-offset-[-2px] {look} {className}"
  {...rest}
>
  {@render children?.()}
</button>
