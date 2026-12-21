<script lang="ts">
  import type { HTMLButtonAttributes } from "svelte/elements";
  import type { IconName } from "../../lib/icons";
  import { tip } from "../../lib/overlay.svelte";
  import Icon from "./Icon.svelte";

  type Props = HTMLButtonAttributes & {
    icon: IconName;
    label: string;
    /** Shortcut to show in the tooltip. */
    keys?: string;
    tone?: "plain" | "bad" | "ok" | "solid-bad";
    size?: "xs" | "sm" | "md" | "lg";
    /** For toggles: whether it is on. */
    pressed?: boolean;
    /** Small corners, for a row of buttons in a tight frame, or a circle. Set here
        rather than with a class, where Tailwind's order would decide. */
    corners?: "sm" | "md" | "full";
  };

  let {
    icon,
    label,
    keys = "",
    tone = "plain",
    size = "md",
    pressed,
    corners = "md",
    class: className = "",
    ...rest
  }: Props = $props();

  const sizes = {
    xs: "size-5 text-[1rem]",
    sm: "size-6 text-[0.95rem]",
    md: "size-8 text-[1.1rem]",
    lg: "size-10 text-[1.5rem]",
  };
  // rounded-sm rounded-md rounded-full: the classes `corners` picks.
  const tones = {
    plain: "text-gray-200 hover:bg-lift hover:text-white",
    bad: "text-bad hover:bg-bad/15",
    ok: "text-ok hover:bg-ok/15",
    "solid-bad": "bg-live text-white hover:bg-rose-500",
  };
</script>

<button
  type="button"
  aria-label={label}
  aria-pressed={pressed}
  class="no-drag inline-flex shrink-0 items-center justify-center transition-colors disabled:opacity-40 rounded-{corners} {sizes[
    size
  ]} {tones[tone]} {pressed && tone === 'plain' ? 'bg-lift text-white' : ''} {className}"
  {@attach tip(label, keys)}
  {...rest}
>
  <Icon name={icon} />
</button>
