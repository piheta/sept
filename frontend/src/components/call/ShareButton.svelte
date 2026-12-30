<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { action, openMenu, type MenuItem } from "../../lib/overlay.svelte";
  import { call } from "../../lib/services";
  import type { ShareQuality } from "../../lib/types";
  import IconButton from "../ui/IconButton.svelte";

  let {
    size = "lg",
    corners = "md",
    class: className = "",
  }: { size?: "md" | "lg"; corners?: "md" | "full"; class?: string } = $props();

  const share = (quality: ShareQuality) =>
    app.attempt("Couldn't share your screen", () => call.share(quality));

  function choose(e: MouseEvent) {
    const items: MenuItem[] = [
      action("Text and code (sharpest)", "code", () => void share("text")),
      action("Balanced", "monitor", () => void share("balanced")),
      action("Games and video (smoothest)", "play", () => void share("motion")),
      { type: "note", text: "Others see a preview before they join" },
    ];
    if (call.sharing.length) {
      items.push(
        { type: "line" },
        action(app.stopLabel, "screen-share-off", () => app.stopSharing(), true),
      );
    }
    openMenu(e, "Share a screen", items, true);
  }
</script>

<IconButton
  icon="screen-share"
  label={call.sharing.length ? "Share another screen" : "Share your screen"}
  {size}
  {corners}
  class={className}
  tone={call.sharing.length ? "ok" : "plain"}
  disabled={call.status !== "connected"}
  aria-haspopup="menu"
  onclick={choose}
/>
