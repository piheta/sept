<script lang="ts">
  import type { HTMLButtonAttributes } from "svelte/elements";
  import type { IconName } from "../../lib/icons";
  import Icon from "./Icon.svelte";

  type Props = HTMLButtonAttributes & {
    icon?: IconName;
    look?: "main" | "quiet" | "glass" | "danger" | "bad";
    small?: boolean;
  };
  let {
    icon,
    look = "quiet",
    small = false,
    class: className = "",
    children,
    ...rest
  }: Props = $props();

  /** White for the one action that matters, glass for one over a picture, bad for what asks first. */
  const looks = {
    main: "bg-white text-gray-900 hover:bg-gray-200",
    quiet: "text-gray-200 hover:bg-white/10",
    glass: "bg-white/12 text-white shadow-[var(--edge)] hover:bg-white/18",
    danger: "bg-live text-white hover:bg-rose-500",
    bad: "text-bad hover:bg-bad/15",
  };
</script>

<button
  type="button"
  class="no-drag inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40 {small
    ? 'h-7 px-2.5 text-[0.82rem]'
    : 'h-8 px-3.5 text-[0.9rem]'} {looks[look]} {className}"
  {...rest}
>
  {#if icon}<Icon name={icon} />{/if}
  {@render children?.()}
</button>
