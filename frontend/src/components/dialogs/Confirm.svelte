<script lang="ts">
  import type { Snippet } from "svelte";
  import { autofocus } from "../../lib/focus";
  import { reason } from "../../lib/reason";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";

  type Props = {
    title: string;
    confirm: string;
    look?: "danger" | "main";
    onconfirm: () => Promise<unknown>;
    onclose: () => void;
    children: Snippet;
  };
  let { title, confirm, look = "danger", onconfirm, onclose, children }: Props = $props();

  let busy = $state(false);
  let error = $state("");
  const opened = performance.now();

  /**
   * Whether this is the second click of a double click, which was meant for what opened this.
   * That can be in the same spot, so later clicks count, however quick they are.
   */
  const early = (e: MouseEvent) => e.detail > 1 && performance.now() - opened < 400;

  async function run() {
    busy = true;
    try {
      await onconfirm();
      onclose();
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<Modal {title} {onclose}>
  <div class="text-[0.92rem] text-gray-300">{@render children()}</div>
  {#if error}<p class="mt-2 text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
  <div class="mt-4 flex justify-end gap-2">
    <Button onclick={onclose}>Cancel</Button>
    <Button {look} disabled={busy} onclick={(e) => early(e) || run()} {@attach autofocus}>
      {confirm}
    </Button>
  </div>
</Modal>
