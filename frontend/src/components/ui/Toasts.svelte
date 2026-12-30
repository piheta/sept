<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import Button from "./Button.svelte";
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
  class="fixed inset-auto top-[calc(var(--bar)+0.75rem)] right-3 m-0 w-72 max-w-[calc(100vw-1.5rem)] space-y-2 overflow-visible bg-transparent text-white"
  {@attach raise}
>
  {#each app.toasts as { device, ...toast } (toast.id)}
    <div class="floating flex animate-appear gap-2 rounded-lg p-2.5">
      <Icon
        name={toast.tone === "error" ? "alert" : "bell"}
        class="mt-0.5 {toast.tone === 'error' ? 'text-bad' : 'text-gray-400'}"
      />
      <div class="min-w-0 flex-1 text-[0.88rem] leading-snug">
        <strong class="block font-semibold">{toast.title}</strong>
        <span class="line-clamp-3 text-gray-300">{toast.text}</span>
        {#if device}
          <Button
            look="glass"
            class="mt-2"
            small
            onclick={() => {
              app.dismiss(toast.id);
              app.dialog = { kind: "remove-device", device: toast.lost ? null : device };
            }}
          >
            {toast.lost ? "Remove them" : "Not me"}
          </Button>
        {/if}
      </div>
      <IconButton icon="x" label="Dismiss" size="sm" onclick={() => app.dismiss(toast.id)} />
    </div>
  {/each}
</div>
