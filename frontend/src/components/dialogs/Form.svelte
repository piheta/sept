<script lang="ts">
  import type { Snippet } from "svelte";
  import { writing } from "../../lib/drafts.svelte";
  import { reason } from "../../lib/reason";
  import Button from "../ui/Button.svelte";

  /** The fields of a dialog, with the button that saves them, and what goes wrong. */
  type Props = {
    confirm: string;
    /** Whether nothing is missing. */
    ready: boolean;
    onsave: () => Promise<unknown>;
    onclose: () => void;
    /** Deletes what the dialog is about. Its button takes the place of "Cancel". */
    remove?: { label: string; run: () => void };
    children: Snippet;
  };
  let { confirm, ready, onsave, onclose, remove, children }: Props = $props();

  let busy = $state(false);
  let error = $state("");
  writing(() => true);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!ready || busy) return;
    busy = true;
    try {
      await onsave();
      onclose();
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<form class="space-y-3" onsubmit={submit}>
  {@render children()}
  {#if error}<p class="text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
  <div class="flex justify-end gap-2 pt-1">
    {#if remove}
      <Button look="bad" class="mr-auto" onclick={remove.run}>{remove.label}</Button>
    {:else}
      <Button onclick={onclose}>Cancel</Button>
    {/if}
    <Button type="submit" look="main" disabled={!ready || busy}>{confirm}</Button>
  </div>
</form>
