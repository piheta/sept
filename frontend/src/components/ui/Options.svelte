<script lang="ts" module>
  export type Option = { value: string; label: string };
</script>

<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "./Icon.svelte";
  import Popover from "./Popover.svelte";

  type Props = {
    id: string;
    /** What it's for, in a field. It gets the focus back. */
    anchor: HTMLElement;
    label: string;
    options: Option[];
    value: string;
    /** What it opens at if none of them is chosen. */
    near?: string;
    /** Whether the arrow keys go through it at once, or stay with the field. */
    focus?: boolean;
    onpick: (value: string) => void;
    onclose: () => void;
  };
  let { id, anchor, label, options, value, near, focus = true, onpick, onclose }: Props = $props();

  let list = $state<HTMLElement>();
  const field = $derived(anchor.closest<HTMLElement>(".field") ?? anchor);

  // Only now does the popover show, and so knows where its options are.
  $effect(() => {
    untrack(() => {
      const at = [value, near].map((v) => options.findIndex((o) => o.value === v));
      const item = list?.children[Math.max(0, at.find((i) => i >= 0) ?? 0)] as HTMLElement;
      list!.scrollTop = item.offsetTop - (list!.clientHeight - item.offsetHeight) / 2;
      if (focus) item.focus({ preventScroll: true });
    });
  });

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const items = [...e.currentTarget.children] as HTMLElement[];
    const at = items.indexOf(document.activeElement as HTMLElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[e.key];
    if (to !== undefined) {
      e.preventDefault();
      items[Math.max(0, Math.min(to, items.length - 1))]?.focus();
    } else if (e.key === "Tab") {
      e.preventDefault();
      anchor.focus();
      onclose();
    } else if (e.key.length === 1 && e.key !== " ") {
      // A letter goes to the next one that begins with it.
      const next = [...items.slice(at + 1), ...items.slice(0, at + 1)];
      next.find((i) => i.innerText.toLowerCase().startsWith(e.key.toLowerCase()))?.focus();
    }
  }
</script>

<Popover {id} anchor={field} {label} role="listbox" {onclose}>
  <div
    class="relative max-h-60 max-w-80 overflow-y-auto scroll-thin p-1"
    style:min-width="{field.offsetWidth}px"
    role="presentation"
    {onkeydown}
    bind:this={list}
  >
    {#each options as option (option.value)}
      <button
        type="button"
        role="option"
        aria-selected={option.value === value}
        tabindex="-1"
        class="flex h-8 w-full items-center gap-3 rounded-md px-2 text-left text-[0.92rem] outline-none hover:bg-hover focus:bg-hover {option.value ===
        value
          ? 'text-white'
          : 'text-gray-300'}"
        onclick={() => {
          onpick(option.value);
          anchor.focus();
          onclose();
        }}
      >
        <span class="truncate">{option.label}</span>
        {#if option.value === value}<Icon name="check" class="ml-auto" />{/if}
      </button>
    {/each}
  </div>
</Popover>
