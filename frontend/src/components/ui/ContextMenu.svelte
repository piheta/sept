<script lang="ts">
  import { autofocus } from "../../lib/focus";
  import { noteClosed, overlay } from "../../lib/overlay.svelte";
  import Icon from "./Icon.svelte";
  import Popover from "./Popover.svelte";
  import ProfileCard from "./ProfileCard.svelte";
  import Swatch from "./Swatch.svelte";
  import VolumeSlider from "./VolumeSlider.svelte";

  /**
   * An open dialog blocks everything outside of it, so each has a place for menus of its own.
   * This is how many dialogs this one is inside of.
   */
  let { depth = 0 }: { depth?: number } = $props();

  const menu = $derived(overlay.dialogs === depth ? overlay.menu : null);
  let node = $state<HTMLElement>();
  let before: Element | null = null;

  const focusable = "[role^=menuitem], input";
  const row =
    "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[0.9rem] outline-none hover:bg-lift focus-visible:bg-lift";

  // On macOS a context menu opens while the button is still down, and letting go
  // would dismiss an "auto" popover. So this one is dismissed by hand.
  function close() {
    if (!menu) return;
    overlay.menu = null;
    if (before instanceof HTMLElement) before.focus({ preventScroll: true });
  }

  let openedAt = 0;
  /** Whether the pointer went down in the menu. Dragging its slider can end anywhere. */
  let pressedInside = false;

  function onclickcapture(e: MouseEvent) {
    if (!menu || e.ctrlKey) return;
    if (pressedInside || node?.contains(e.target as Node)) {
      // A double click on a name isn't meant for what the menu then has under the pointer.
      if (e.detail > 1 && performance.now() - openedAt < 500) e.stopPropagation();
      return;
    }
    noteClosed();
    close();
  }

  function onescape(e: KeyboardEvent) {
    if (!menu || (e.key !== "Escape" && e.key !== "Tab")) return;
    e.preventDefault();
    e.stopPropagation();
    close();
  }

  function opened(menuNode: HTMLElement) {
    openedAt = performance.now();
    before = document.activeElement;
    const first = menuNode.querySelector<HTMLElement>(focusable);
    // With the pointer, no item is to light up before it gets there.
    autofocus(first && (menu?.keys || first.matches("input")) ? first : menuNode);
  }

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const items = [...e.currentTarget.querySelectorAll<HTMLElement>(focusable)];
    const at = items.indexOf(document.activeElement as HTMLElement);
    const next = at < 0 && step < 0 ? items.length - 1 : (at + step + items.length) % items.length;
    items[next]?.focus();
  }
</script>

<svelte:window
  onpointerdowncapture={(e) => (pressedInside = !!node?.contains(e.target as Node))}
  {onclickcapture}
  onkeydowncapture={onescape}
  onblur={close}
/>

{#if menu}
  {#key menu}
    <Popover anchor={menu.anchor} role="menu" mode="manual" label={menu.label} onclose={close}>
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        bind:this={node}
        tabindex="-1"
        class="scroll-thin max-h-[calc(100vh-1rem)] w-max max-w-72 min-w-52 overflow-x-hidden overflow-y-auto p-1 outline-none"
        {onkeydown}
        {@attach opened}
      >
        {#each menu.items as item, i (i)}
          {#if item.type === "line"}
            <div class="my-1 h-px bg-line"></div>
          {:else if item.type === "note"}
            <p class="px-2 pt-1 pb-1.5 text-[0.8rem] text-gray-400">{item.text}</p>
          {:else if item.type === "profile"}
            <ProfileCard id={item.key} name={item.name} roles={item.roles} class="-m-1 mb-1 w-72" />
          {:else if item.type === "volume"}
            <VolumeSlider id={item.key} of={item.of} />
          {:else if item.type === "role"}
            <button
              type="button"
              role="menuitemcheckbox"
              aria-checked={item.has()}
              class="{row} text-gray-200"
              onclick={item.run}
            >
              <Swatch colour={item.role.colour} />
              <span class="truncate">{item.role.name}</span>
              {#if item.has()}<Icon name="check" class="ml-auto" />{/if}
            </button>
          {:else}
            <button
              type="button"
              role="menuitem"
              class="{row} {item.danger ? 'text-bad' : 'text-gray-200'}"
              onclick={() => {
                close();
                item.run();
              }}
            >
              <Icon name={item.icon} class="opacity-80" />
              {item.label}
            </button>
          {/if}
        {/each}
      </div>
    </Popover>
  {/key}
{/if}
