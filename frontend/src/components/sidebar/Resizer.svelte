<script lang="ts">
  type Props = {
    slim: boolean;
    width: number;
    disabled: boolean;
    onresize: (width: number, done: boolean) => void;
  };
  let { slim, width, disabled, onresize }: Props = $props();

  let drag: { x: number; from: number } | null = null;
  let last = 0;

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (disabled) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    drag = { x: e.clientX, from: slim ? 0 : width };
    last = drag.from;
  }

  function onpointermove(e: PointerEvent) {
    if (drag) onresize((last = drag.from + e.clientX - drag.x), false);
  }

  function end() {
    if (drag && last !== drag.from) onresize(last, true);
    drag = null;
  }

  function onkeydown(e: KeyboardEvent) {
    const step = { ArrowLeft: -20, ArrowRight: 20 }[e.key];
    if (!step || disabled) return;
    e.preventDefault();
    if (slim) onresize(step > 0 ? 180 : 0, true);
    else onresize(width === 180 && step < 0 ? 0 : width + step, true);
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  role="separator"
  aria-orientation="vertical"
  aria-label="Sidebar width"
  aria-valuenow={slim ? 0 : width}
  aria-valuemin={0}
  aria-valuemax={600}
  tabindex={disabled ? -1 : 0}
  class="w-2 shrink-0 touch-none rounded-full transition-colors {disabled
    ? ''
    : 'cursor-col-resize hover:bg-white/5 active:bg-white/10'}"
  {onpointerdown}
  {onpointermove}
  onpointerup={end}
  onpointercancel={end}
  {onkeydown}
></div>
