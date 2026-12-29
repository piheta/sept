<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { inPane } from "../../lib/pane";
  import { call } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";

  const pane = inPane();
  /** Of two panes, the one with the call says what went wrong with it, or else the active one. */
  const here = $derived(!pane || (app.callPane ?? app.pane) === pane);
</script>

{#if call.error && here}
  <p
    class="mx-2 mt-2 flex shrink-0 items-center gap-2 rounded-md bg-bad/15 py-1 pr-1 pl-2.5 text-[0.88rem] text-rose-100"
    role="alert"
  >
    <Icon name="alert" class="text-bad" />
    <span class="flex-1">{call.error}</span>
    <IconButton icon="x" label="Dismiss" size="sm" onclick={() => call.dismissError()} />
  </p>
{/if}
