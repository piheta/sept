<script lang="ts">
  import { untrack } from "svelte";
  import { cubicOut } from "svelte/easing";
  import { prefersReducedMotion, Tween } from "svelte/motion";
  import { app } from "../../lib/app.svelte";
  import Avatar from "../ui/Avatar.svelte";
  import LiveBadge from "../ui/LiveBadge.svelte";

  /**
   * Who is at a screen: whoever shares it, in the middle of the tile, and we beside them once we look.
   * When the picture is there, both make room for it and go into the label in the corner.
   */
  type Props = {
    owner: string;
    label: string;
    /** We look at it, or watch it. */
    here: boolean;
    /** Its picture shows. */
    seen: boolean;
    /** Which side we come from: -1 is left, and 1 right. */
    side: number;
    class?: string;
  };
  let { owner, label, here, seen, side, class: className = "" }: Props = $props();

  /** In the corner, in px. */
  const SMALL = 14;
  const STEP = 16;

  let width = $state(0);
  let height = $state(0);
  const size = $derived(Math.max(28, Math.min(80, 0.32 * Math.min(width, height))));

  const ms = (n: number) => (prefersReducedMotion.current ? 0 : n);
  /** How far we have come, and how far both have gone to the corner. */
  const near = new Tween(untrack(() => +here));
  const away = new Tween(untrack(() => +seen));
  $effect(() => void near.set(+here, { duration: ms(here ? 420 : 280), easing: cubicOut }));
  $effect(() => void away.set(+seen, { duration: ms(seen ? 480 : 320), easing: cubicOut }));

  function place(ours: boolean) {
    const at = near.current;
    const go = away.current;
    const aside = ours ? side * (0.54 * at + (1 - at) * 1.6) : -side * 0.54 * at;
    const right = ours === side > 0;
    const x = (width / 2 + aside * size) * (1 - go) + (10 + SMALL / 2 + (right ? STEP : 0)) * go;
    const y = (height / 2 - 8) * (1 - go) + (height - 14) * go;
    // A little in a curve, as they leave to the side first.
    const arc = Math.sin(go * Math.PI) * 0.08 * height;
    return `translate(${x - size / 2}px, ${y - size / 2 + arc}px) scale(${1 + (SMALL / size - 1) * go})`;
  }
</script>

<div
  class="pointer-events-none absolute inset-0 {className}"
  bind:clientWidth={width}
  bind:clientHeight={height}
>
  <span
    class="absolute bottom-1 left-1 flex max-w-[calc(100%-0.5rem)] items-center gap-1.5 rounded-md bg-black/55 px-1.5 text-[0.78rem] leading-5"
    style:padding-left="{6 + away.current * (SMALL + STEP * near.current + 6)}px"
  >
    <LiveBadge />
    <span class="truncate">{label}</span>
  </span>
  {#if width}
    <div aria-hidden="true" class="absolute top-0 left-0" style:transform={place(false)}>
      <Avatar id={owner} size="{size}px" />
    </div>
    {#if app.me && near.current}
      <div
        aria-hidden="true"
        class="absolute top-0 left-0"
        style:transform={place(true)}
        style:opacity={near.current}
      >
        <Avatar id={app.me.key} size="{size}px" />
      </div>
    {/if}
  {/if}
</div>
