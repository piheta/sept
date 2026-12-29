<script lang="ts">
  import { cubicOut } from "svelte/easing";
  import { app, type Pane } from "../lib/app.svelte";
  import { tip } from "../lib/overlay.svelte";
  import { EASE, GAP, MIN, MS, RATIOS, split, type Look } from "../lib/split.svelte";
  import PaneView from "./PaneView.svelte";
  import Avatar from "./ui/Avatar.svelte";
  import Icon from "./ui/Icon.svelte";

  let width = $state(0);
  let area: HTMLElement;
  /** True while sizes change by hand, which they follow at once, without sliding. */
  let resizing = $state(false);
  let settle: ReturnType<typeof setTimeout> | undefined;

  $effect(() => {
    if (width) app.roomForTwo = width >= 2 * MIN + GAP;
  });

  /**
   * True for a moment when panes first show or a side closes: they take their place
   * at once. Only a side opening beside another slides in.
   */
  let snapping = $state(false);
  let count = 0;
  $effect.pre(() => {
    const now = app.shown.length;
    if (now < count || count === 0) {
      snapping = true;
      setTimeout(() => (snapping = false), 50);
    }
    count = now;
  });

  /** Measures the area. Neither the first size nor a window or sidebar being resized is animated. */
  function measure(node: HTMLElement) {
    const observer = new ResizeObserver(() => {
      resizing = true;
      clearTimeout(settle);
      settle = setTimeout(() => (resizing = false), 150);
      width = node.clientWidth;
    });
    observer.observe(node);
    return () => observer.disconnect();
  }

  /** Left to right: the panes on screen, and where a drop would open (null). */
  const slots = $derived.by(() => {
    const list: (Pane | null)[] = [...app.shown];
    const target = split.target;
    if (target && "side" in target && list.length === 1) {
      list.splice(target.side === "left" ? 0 : 1, 0, null);
    }
    return list;
  });

  /** Where each slot is. Two share the width as chosen, and neither gets too narrow. */
  const boxes = $derived.by(() => {
    if (slots.length < 2) return [{ left: 0, width }];
    const room = width - GAP;
    const first = Math.round(Math.max(Math.min(room * split.ratio, room - MIN), MIN));
    return [
      { left: 0, width: first },
      { left: first + GAP, width: room - first },
    ];
  });

  /**
   * In a fixed order: an element moved within the page loses its slide, so
   * panes keep their place in it, and only their position changes.
   */
  const items = $derived(
    slots.map((pane, at) => ({ key: pane?.id ?? 0, pane, at })).sort((a, b) => a.key - b.key),
  );

  const two = $derived(slots.length === 2 && !!slots[0] && !!slots[1]);
  /** The side the close button closes: the one not in use. */
  const other = $derived(two ? app.shown.find((p) => p !== app.pane) : undefined);
  const otherName = $derived.by(() => {
    const s = other?.server;
    if (!s) return "";
    return s.peer ? app.nameOf(s.peer, s) : (other?.channel?.name ?? s.name);
  });

  const slide = $derived(
    resizing || snapping ? "none" : `left ${MS}ms ${EASE}, width ${MS}ms ${EASE}`,
  );
  const fade = "opacity 200ms";

  /** Grows a pane out of the edge it is at, and shrinks a preview back into it. */
  function grow(
    node: HTMLElement,
    { edge, fades = true }: { edge: "left" | "right"; fades?: boolean },
  ) {
    if (split.landing || resizing || snapping) return { duration: 0 };
    const left = parseFloat(node.style.left) || 0;
    const full = parseFloat(node.style.width) || 0;
    const from = edge === "left" ? left : left + full;
    return {
      duration: MS,
      easing: cubicOut,
      css: (t: number) =>
        `left: ${from + (left - from) * t}px; width: ${full * t}px` +
        (fades ? `; opacity: ${Math.min(1, t * 2)}` : ""),
    };
  }

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (e.button !== 0 || e.target !== e.currentTarget) return;
    // A press would also start selecting text, which the drag then extends across
    // both sides. Stop that, and turn selection off until the drag ends.
    e.preventDefault();
    e.currentTarget.focus({ preventScroll: true });
    document.documentElement.classList.add("select-none");
    e.currentTarget.setPointerCapture(e.pointerId);
    resizing = true;
  }

  function onpointermove(e: PointerEvent) {
    if (!resizing || !(e.currentTarget as Element).hasPointerCapture(e.pointerId)) return;
    const box = area.getBoundingClientRect();
    split.resize((e.clientX - box.left - GAP / 2) / (box.width - GAP), false);
  }

  function end() {
    document.documentElement.classList.remove("select-none");
    resizing = false;
    split.resize(split.ratio, true);
  }

  function onkeydown(e: KeyboardEvent) {
    const step = { ArrowLeft: -0.05, ArrowRight: 0.05 }[e.key];
    if (!step || e.target !== e.currentTarget) return;
    e.preventDefault();
    split.resize(split.ratio + step, true);
  }
</script>

{#snippet looks(look: Look | null)}
  {#if look?.person}
    <Avatar id={look.person} size="1.75rem" />
  {:else if look?.icon}
    <Icon name={look.icon} size="1.75rem" class="text-gray-400" />
  {/if}
  <span class="max-w-full truncate">{look?.name}</span>
{/snippet}

<div bind:this={area} {@attach measure} class="relative min-h-0 flex-1" data-panes>
  <!-- Until the area is measured, the panes would show at the wrong size for a frame. -->
  {#if width}
    {#each items as { key, pane, at } (key)}
      {const box = $derived(boxes[at] ?? boxes[0])}
      {#if pane}
        <!-- Of two, the one the sidebar opens things in has a soft glow behind it. It goes
             around the panel alone, not a chat's composer below it, and is cut off halfway
             across each gap, so it never reaches what's beside it. -->
        <div
          aria-hidden="true"
          class="pointer-events-none absolute top-0 rounded-panel shadow-[0_0_4px_1px_color-mix(in_oklab,var(--color-accent)_35%,transparent)] {two &&
          pane === app.pane
            ? 'opacity-100'
            : 'opacity-0'}"
          style:bottom="{pane.below}px"
          style:left="{box.left}px"
          style:width="{box.width}px"
          style:transition={snapping ? "none" : resizing ? fade : `${slide}, ${fade}`}
          style:clip-path="inset(-16px -{GAP / 2}px)"
          in:grow={{ edge: at === 0 ? "left" : "right", fades: false }}
        ></div>
      {/if}
      <div
        class="absolute inset-y-0 flex overflow-hidden {at === 0 ? 'justify-end' : ''}"
        style:left="{box.left}px"
        style:width="{box.width}px"
        style:transition={slide}
        data-pane={pane?.id ?? "preview"}
        onpointerdowncapture={() => pane && app.focus(pane)}
        onfocusin={() => pane && app.focus(pane)}
        transition:grow={{ edge: at === 0 ? "left" : "right" }}
      >
        {#if pane}
          <PaneView {pane} />
          {#if split.target && "pane" in split.target && split.target.pane === pane}
            <!-- The pane a drop replaces. What replaces it is under the pointer. -->
            <div
              class="pointer-events-none absolute inset-0 z-20 animate-appear rounded-panel bg-gray-950/50 ring-1 ring-accent/35 ring-inset"
            ></div>
          {/if}
        {:else}
          <!-- Where the dragged channel or chat will open. -->
          <div
            class="flex flex-1 flex-col items-center justify-center gap-2 rounded-panel border border-dashed border-accent/35 bg-panel px-4 text-gray-300"
            style:min-width="{MIN}px"
          >
            {@render looks(split.look)}
          </div>
        {/if}
      </div>
    {/each}

    {#if two}
      <!-- Drag to resize. The button on it closes the side not in use. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label="Width of the two sides"
        aria-valuenow={Math.round(split.ratio * 100)}
        aria-valuemin={RATIOS[0] * 100}
        aria-valuemax={RATIOS[1] * 100}
        tabindex="0"
        class="absolute inset-y-0 z-10 animate-appear cursor-col-resize touch-none rounded-full hover:bg-white/5 active:bg-white/10"
        style:left="{boxes[0].width}px"
        style:width="{GAP}px"
        style:transition={resizing ? "none" : `left ${MS}ms ${EASE}, background-color 150ms`}
        {onpointerdown}
        {onpointermove}
        {@attach () => () => document.documentElement.classList.remove("select-none")}
        onpointerup={end}
        onpointercancel={end}
        ondblclick={(e) => e.target === e.currentTarget && split.resize(0.5, true)}
        {onkeydown}
      >
        {#if other}
          <button
            type="button"
            aria-label="Close {otherName}"
            class="floating absolute top-[1.75rem] left-1/2 flex size-5 -translate-1/2 cursor-pointer items-center justify-center rounded-full text-[0.75rem] text-gray-400 hover:bg-gray-800 hover:text-white short:top-[1.375rem]"
            {@attach tip(`Close ${otherName}`)}
            onclick={() => app.closePane(other)}
          >
            <Icon name="x" />
          </button>
        {/if}
      </div>
    {/if}
  {/if}
</div>
