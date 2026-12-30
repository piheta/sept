<script module lang="ts">
  import { load, save } from "../../lib/storage";

  const folded = $state<Record<string, boolean>>(load("folded", {}));
</script>

<script lang="ts">
  import type { Snippet } from "svelte";
  import { justDropped } from "../../lib/press";
  import Icon from "../ui/Icon.svelte";
  import Muted from "../ui/Muted.svelte";

  type Props = {
    /** Remembers whether this section is folded. */
    id: string;
    title: string;
    dim?: boolean;
    /** For something we aren't part of any more. */
    gone?: boolean;
    muted?: boolean;
    /** Whether the section's own page is on screen: in the active pane, or in the other one. */
    selected?: boolean;
    shown?: boolean;
    /** Stands before the title, in place of the arrow that shows it folds. */
    icon?: Snippet;
    /** Beside the title. Gets whether the section is open. */
    marks?: Snippet<[boolean]>;
    /** Buttons that appear when the pointer is on the header. */
    actions?: Snippet;
    /** At the right edge, and always there. */
    end?: Snippet;
    /** What a click on the title does, instead of folding. */
    onclick?: () => void;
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
    gone = false,
    muted = false,
    selected = false,
    shown = false,
    icon,
    marks,
    actions,
    end,
    onclick,
    oncontextmenu,
    onpointerdown,
    children,
  }: Props = $props();

  const open = $derived(!folded[id]);

  function fold() {
    folded[id] = open;
    save("folded", folded);
  }
</script>

<section class="pb-1">
  <h2 class="group mt-2 flex items-center pb-1 pl-3">
    <button
      type="button"
      data-row
      class="flex min-w-0 flex-1 items-center rounded-md text-left text-[0.84rem] leading-6 [&>svg]:opacity-55 {selected
        ? 'font-bold'
        : 'font-semibold'} {gone
        ? 'text-gray-400 opacity-70 grayscale'
        : selected || shown
          ? 'text-white'
          : dim
            ? 'text-gray-400'
            : 'text-gray-300'}"
      aria-expanded={onclick ? undefined : open}
      aria-current={selected ? "page" : undefined}
      onclick={() => justDropped() || (onclick ?? fold)()}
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
      <span class="truncate {icon ? 'ml-2' : 'ml-1'} {gone ? 'pr-0.5 font-normal italic' : ''}">
        {title}
      </span>
      {@render marks?.(open)}
    </button>
    <span class="relative flex shrink-0">
      {#if muted}
        <!-- Where the buttons are, and it makes room for them. A click leaves the focus on the
          title, which is no reason to: only the keyboard's focus is. -->
        <span
          class="pointer-events-none absolute inset-y-0 right-2.5 flex items-center transition-opacity duration-150 group-hover:opacity-0 group-has-focus-visible:opacity-0"
        >
          <Muted />
        </span>
      {/if}
      {#if actions}
        <span
          class="flex opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-has-focus-visible:opacity-100"
        >
          {@render actions()}
        </span>
      {/if}
    </span>
    {@render end?.()}
  </h2>
  {@render children(open)}
</section>
