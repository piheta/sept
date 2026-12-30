<script lang="ts">
  import { tick } from "svelte";
  import { autofocus } from "../../lib/focus";
  import {
    columnOf,
    daysOf,
    isoDay,
    longDayOf,
    monthOf,
    movedBy,
    startOf,
    weekdays,
  } from "../../lib/time";
  import IconButton from "./IconButton.svelte";

  /** A month to pick a day from. */
  type Props = {
    value: string;
    min: string;
    /** Whether a day has the focus at once. With the pointer, none is to light up. */
    keys: boolean;
    onpick: (day: string) => void;
  };
  let { value, min, keys, onpick }: Props = $props();

  const today = isoDay(new Date());
  const allowed = (day: string) => (day < min ? min : day);
  // The arrow keys start from this day, and its month is the one to see.
  // svelte-ignore state_referenced_locally
  let at = $state(value || allowed(today));
  const days = $derived(daysOf(at));

  const dayIn = (calendar: HTMLElement) =>
    calendar.querySelector<HTMLElement>("[tabindex='0'][aria-pressed]");

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const moves: Record<string, () => string> = {
      ArrowLeft: () => movedBy(at, -1),
      ArrowRight: () => movedBy(at, 1),
      ArrowUp: () => movedBy(at, -7),
      ArrowDown: () => movedBy(at, 7),
      PageUp: () => movedBy(at, 0, -1),
      PageDown: () => movedBy(at, 0, 1),
    };
    const to = moves[e.key]?.();
    if (!to) return;
    e.preventDefault();
    at = allowed(to);
    const calendar = e.currentTarget;
    void tick().then(() => dayIn(calendar)?.focus());
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="w-64 p-3 outline-none"
  tabindex="-1"
  {onkeydown}
  {@attach (node) => autofocus((keys && dayIn(node)) || node)}
>
  <div class="mb-2 flex items-center">
    <p class="ml-1.5 text-[0.95rem] font-semibold" aria-live="polite">{monthOf(+startOf(at))}</p>
    <IconButton
      icon="chevron-down"
      label="Month before"
      size="sm"
      class="ml-auto [&>svg]:rotate-90"
      disabled={days[0] <= min}
      onclick={() => (at = allowed(movedBy(at, 0, -1)))}
    />
    <IconButton
      icon="chevron-down"
      label="Next month"
      size="sm"
      class="[&>svg]:-rotate-90"
      onclick={() => (at = movedBy(at, 0, 1))}
    />
  </div>
  <div
    class="grid grid-cols-7 text-center text-[0.78rem] leading-6 text-gray-400"
    aria-hidden="true"
  >
    {#each weekdays as day, i (i)}<span>{day}</span>{/each}
  </div>
  <div class="grid min-h-40 grid-cols-7 content-start justify-items-center">
    {#each days as day, i (day)}
      <button
        type="button"
        aria-label={longDayOf(day)}
        aria-current={day === today ? "date" : undefined}
        aria-pressed={day === value}
        tabindex={day === at ? 0 : -1}
        disabled={day < min}
        style:grid-column-start={i ? undefined : columnOf(day)}
        class="size-8 rounded-md text-[0.9rem] tabular-nums transition-colors disabled:opacity-30 {day ===
        value
          ? 'bg-white font-semibold text-gray-900'
          : `enabled:hover:bg-hover ${day === today ? 'shadow-[var(--edge)]' : ''}`}"
        onclick={() => onpick(day)}
      >
        {i + 1}
      </button>
    {/each}
  </div>
</div>
