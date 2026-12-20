<script lang="ts">
  import type { Snippet } from "svelte";
  import { app } from "../../lib/app.svelte";
  import Button from "../ui/Button.svelte";

  let { onclose, children }: { onclose: () => void; children: Snippet } = $props();

  function settings() {
    onclose();
    app.openSettings("connection");
  }
</script>

<p class="text-[0.92rem] text-gray-300">{@render children()}</p>
<div class="mt-4 flex justify-end gap-2">
  <Button onclick={onclose}>Cancel</Button>
  <Button look="main" onclick={settings}>Add a node</Button>
</div>
