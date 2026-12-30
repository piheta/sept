<script lang="ts">
  import { untrack, type Snippet } from "svelte";
  import { justClosed, overlay } from "../../lib/overlay.svelte";
  import ContextMenu from "./ContextMenu.svelte";
  import IconButton from "./IconButton.svelte";

  type Props = {
    title: string;
    onclose: () => void;
    /** Widths of the standard dialogs; "bare" leaves layout to the content. */
    size?: "sm" | "bare";
    class?: string;
    children: Snippet;
  };
  let { title, onclose, size = "sm", class: className = "", children }: Props = $props();

  /**
   * A click there closes the dialog, but not the second one of a double click on what opened it,
   * and not the one that closes a list or a menu in it.
   */
  let pressedBackdrop = false;

  /** What had the focus before, if that wasn't visible. */
  let before: Element | null = null;

  function open(node: HTMLDialogElement) {
    const focused = document.activeElement;
    if (!focused?.matches(":focus-visible")) before = focused;
    node.showModal();
  }

  function closed() {
    // It gets the focus back, and after Escape it would light up.
    if (before instanceof HTMLElement && before === document.activeElement) before.blur();
    onclose();
  }

  let depth = $state(-1);
  $effect(() => {
    depth = untrack(() => ++overlay.dialogs);
    return () => {
      overlay.dialogs--;
      overlay.menu = null;
    };
  });
</script>

<dialog
  aria-label={title}
  class="m-auto max-h-[calc(100vh-1.5rem)] max-w-[calc(100vw-1.5rem)] floating animate-appear overflow-auto rounded-panel text-white outline-none scroll-thin {size ===
  'sm'
    ? 'w-96 p-4'
    : ''} {className}"
  {@attach open}
  onclose={closed}
  onpointerdown={(e) => (pressedBackdrop = e.target === e.currentTarget)}
  onclick={(e) =>
    pressedBackdrop &&
    e.detail < 2 &&
    e.target === e.currentTarget &&
    !justClosed() &&
    e.currentTarget.close()}
>
  {#if size === "sm"}
    <div class="mb-3 flex items-center justify-between">
      <h2 class="text-[1.1rem] font-semibold">{title}</h2>
      <IconButton icon="x" label="Close" size="sm" onclick={onclose} />
    </div>
  {/if}
  {@render children()}
  <ContextMenu {depth} />
</dialog>
