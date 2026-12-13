<script lang="ts">
  import { overlay } from "../../lib/overlay.svelte";
  import { keyLabel } from "../../lib/platform";

  function place(node: HTMLElement) {
    $effect(() => {
      const current = overlay.tip;
      if (!current) return;
      // Reopening puts it above any dialog opened since.
      node.showPopover();
      const box = current.anchor.getBoundingClientRect();
      const { offsetWidth: w, offsetHeight: h } = node;
      const toTheRight = current.anchor.closest("[data-tip-side=right]");
      const x = toTheRight ? box.right + 8 : box.left + box.width / 2 - w / 2;
      let y = toTheRight ? box.top + box.height / 2 - h / 2 : box.top - h - 6;
      if (y < 6) y = box.bottom + 6;
      node.style.left = `${Math.max(6, Math.min(x, innerWidth - w - 6))}px`;
      node.style.top = `${Math.min(y, innerHeight - h - 6)}px`;
    });
  }
</script>

{#if overlay.tip}
  <div
    popover="manual"
    role="tooltip"
    class="pointer-events-none fixed inset-auto m-0 max-w-64 rounded-md border border-line bg-raised px-2 py-1 text-[0.8rem] text-gray-100 shadow-xl"
    {@attach place}
  >
    {overlay.tip.text}
    {#if overlay.tip.keys}<kbd class="ml-1.5 font-sans text-gray-400">
        {keyLabel(overlay.tip.keys)}
      </kbd>{/if}
  </div>
{/if}
