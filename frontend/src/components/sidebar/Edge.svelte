<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { tip } from "../../lib/overlay.svelte";
  import { justDropped, markDropped, SLOP } from "../../lib/press";
  import { MS, NARROWEST, sidebar } from "../../lib/sidebar.svelte";
  import { EASE } from "../../lib/split.svelte";
  import Icon from "../ui/Icon.svelte";

  let drag: { x: number; from: number } | null = null;
  let last = 0;

  /** How much waits in a sidebar that is hidden. */
  const news = $derived(sidebar.shown ? 0 : app.waiting);

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (sidebar.tiny || e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    drag = { x: e.clientX, from: sidebar.shown ? sidebar.width : 0 };
    last = drag.from;
  }

  function onpointermove(e: PointerEvent) {
    if (!drag) return;
    const next = drag.from + e.clientX - drag.x;
    if (last === drag.from && Math.abs(next - last) < SLOP) return; // still a click
    if (next !== last) sidebar.resize((last = next), false);
  }

  function end() {
    if (drag && last !== drag.from) {
      sidebar.resize(last, true);
      markDropped();
    }
    drag = null;
  }

  function onkeydown(e: KeyboardEvent) {
    const step = { ArrowLeft: -20, ArrowRight: 20 }[e.key];
    if (!step || sidebar.tiny) return;
    e.preventDefault();
    if (sidebar.hidden) sidebar.resize(step > 0 ? NARROWEST : 0, true);
    else sidebar.resize(sidebar.width === NARROWEST && step < 0 ? 0 : sidebar.width + step, true);
  }
</script>

<!-- Beside the sidebar, or at the edge of the window while that is hidden. -->
<div
  class="group relative w-2 shrink-0 {sidebar.floats || !sidebar.shown ? 'z-20' : ''}"
  style:translate="{sidebar.over ? sidebar.width : 0}px"
  style:transition="translate {MS}ms {EASE}"
>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div
    role="separator"
    aria-orientation="vertical"
    aria-label="Sidebar width"
    aria-valuenow={sidebar.hidden ? 0 : sidebar.width}
    aria-valuemin={0}
    aria-valuemax={600}
    tabindex={sidebar.tiny ? -1 : 0}
    class="h-full touch-none rounded-full transition-colors {sidebar.tiny
      ? ''
      : 'cursor-col-resize hover:bg-white/5 active:bg-white/10'}"
    {onpointerdown}
    {onpointermove}
    onpointerup={end}
    onpointercancel={end}
    onclick={() => !sidebar.shown && !justDropped() && sidebar.toggle()}
    {onkeydown}
  ></div>
  <!-- A grip beside the sidebar. While that is hidden, a nub in the outline of the panel there, to
       click or to pull the sidebar out by. `main.nub` in app.css bends the outline around it. -->
  <button
    type="button"
    aria-label={news
      ? `${sidebar.label}, ${news} unread ${news === 1 ? "message" : "messages"}`
      : sidebar.label}
    class="absolute left-0 flex items-center justify-center {sidebar.shown
      ? 'top-1/2 h-14 w-2 -translate-y-1/2'
      : 'group/nub top-(--nub) h-16 w-4 text-gray-400 transition-colors hover:text-white'}"
    {@attach tip(sidebar.label, "mod+s")}
    {onpointerdown}
    {onpointermove}
    onpointerup={end}
    onpointercancel={end}
    onclick={() => !justDropped() && sidebar.toggle()}
  >
    {#if sidebar.shown}
      <span
        class="h-10 w-1 rounded-full bg-white/25 opacity-0 transition-opacity group-hover:opacity-100 group-has-focus-visible:opacity-100"
      ></span>
    {:else}
      <svg
        class="absolute inset-0 opacity-0 transition-opacity group-hover/nub:opacity-100"
        width="16"
        height="64"
        aria-hidden="true"
      >
        <path d="M0 0H8C8 12 16 14 16 32S8 52 8 64H0Z" fill="#fff" fill-opacity=".07" />
      </svg>
      {#if news}
        <span class="relative text-[0.66rem] leading-none font-bold tracking-tight text-white">
          {news > 9 ? "9+" : news}
        </span>
      {:else}
        <Icon name="chevrons-right" size="0.75rem" />
      {/if}
    {/if}
  </button>
</div>
