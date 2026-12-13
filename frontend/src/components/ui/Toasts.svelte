<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import Icon from "./Icon.svelte";
  import IconButton from "./IconButton.svelte";

  // Errors can come from inside a dialog, so this has to sit above it.
  function raise(node: HTMLElement) {
    $effect(() => {
      if (node.matches(":popover-open")) node.hidePopover();
      if (app.toasts.length) node.showPopover();
    });
  }
</script>

<div
  popover="manual"
  role="status"
  class="fixed inset-auto top-3 right-3 m-0 w-72 max-w-[calc(100vw-1.5rem)] space-y-2 overflow-visible bg-transparent text-white"
  {@attach raise}
>
  {#each app.toasts as toast (toast.id)}
    <div class="flex animate-appear gap-2 rounded-md border border-line bg-raised p-2.5 shadow-2xl">
      <Icon
        name={toast.tone === "error" ? "alert" : "bell"}
        class="mt-0.5 {toast.tone === 'error' ? 'text-bad' : 'text-gray-400'}"
      />
      <svelte:element
        this={toast.open ? "button" : "div"}
        class="min-w-0 flex-1 text-left text-[0.88rem] leading-snug"
        onclick={toast.open &&
          (() => {
            toast.open?.();
            app.dismiss(toast.id);
          })}
        role={toast.open ? "button" : undefined}
      >
        <strong class="block font-semibold">{toast.title}</strong>
        <span class="line-clamp-3 text-gray-300">{toast.text}</span>
      </svelte:element>
      <IconButton icon="x" label="Dismiss" size="sm" onclick={() => app.dismiss(toast.id)} />
    </div>
  {/each}
</div>
