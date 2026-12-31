<script lang="ts">
  import { own } from "../../lib/own";
  import { backend } from "../../lib/services";
  import IconButton from "./IconButton.svelte";

  /** Beside a dialog it takes no focus, like the buttons of a title bar. */
  let { tabindex }: { tabindex?: number } = $props();
</script>

<!-- For the window of a chat, which has no title bar. Its page may ask first, see `leaving`. -->
<IconButton
  icon="x"
  label="Close window"
  {tabindex}
  onclick={() => own && backend.closeChatWindow(own)}
/>
