<script module lang="ts">
  import { load, save } from "../../lib/storage";

  const folded = $state<Record<string, boolean>>(load("folded", {}));
</script>

<script lang="ts">
  import type { Snippet } from "svelte";
  import { justDropped } from "../../lib/press";
  import Icon from "../ui/Icon.svelte";

  type Props = {
    /** Remembers whether this section is folded. */
    id: string;
    title: string;
    dim?: boolean;
    /** Stands before the title, in place of the arrow that shows it folds. */
    icon?: Snippet;
    /** Beside the title. Gets whether the section is open. */
    marks?: Snippet<[boolean]>;
    /** Buttons that appear when the pointer is on the header. */
    actions?: Snippet;
    oncontextmenu?: (e: MouseEvent) => void;
    /** Lets the section be dragged by its header. */
    onpointerdown?: (e: PointerEvent) => void;
    /** Rows. Gets whether the section is open, as some rows stay when it isn't. */
    children: Snippet<[boolean]>;
  };
  let {
    id,
    title,
    dim = false,
    icon,
    marks,
    actions,
    oncontextmenu,
    onpointerdown,
    children,
  }: Props = $props();

  const open = $derived(!folded[id]);

  function toggle() {
    if (justDropped()) return;
    folded[id] = open;
    save("folded", folded);
  }
</script>

<section class="pb-1">
  <h2 class="group mt-2 flex items-center pb-1 pl-3">
    <button
      type="button"
      data-row
      class="flex min-w-0 flex-1 items-center rounded-md text-left text-[0.84rem] leading-6 font-semibold [&>svg]:opacity-55 {dim
        ? 'text-gray-400'
        : 'text-gray-300'}"
      aria-expanded={open}
      onclick={toggle}
      {oncontextmenu}
      {onpointerdown}
    >
      {#if icon}
        {@render icon()}
      {:else}
        <Icon
          name="chevron-down"
          class="transition-transform duration-150 {open ? '' : '-rotate-90'}"
        />
      {/if}
      <span class="truncate {icon ? 'ml-2' : 'ml-1'}">{title}</span>
      {@render marks?.(open)}
    </button>
    {#if actions}
      <span
        class="flex shrink-0 opacity-0 transition-opacity duration-150 group-focus-within:opacity-100 group-hover:opacity-100"
      >
        {@render actions()}
      </span>
    {/if}
  </h2>
  {@render children(open)}
</section>
