<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import type { Server } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";
  import NeedsNode from "./NeedsNode.svelte";

  let { server, onclose }: { server: Server; onclose: () => void } = $props();

  const nodes = $derived.by(() => {
    const { nodes = [], official = [], onlyOwn } = app.snapshot ?? {};
    return [...nodes, ...(onlyOwn ? [] : official)].filter((n) => n !== server.node);
  });
  // svelte-ignore state_referenced_locally
  let node = $state(nodes[0] ?? "");
  let busy = $state(false);
  let error = $state("");

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!node || busy) return;
    const { id, nodeUp } = server;
    busy = true;
    error = "";
    try {
      await backend.moveServer(id, node);
      onclose();
      if (nodeUp) return app.toast("info", "Moved", "Everyone in the server moves along.");
      app.dialog = { kind: "invite", server: id };
      app.toast("info", "Moved", "The old node is down, so send everyone this new invite.");
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<Modal title="Move {server.name}" {onclose}>
  {#if !nodes.length}
    <NeedsNode {onclose}>It is on {server.node}, and you have no other node.</NeedsNode>
  {:else}
    <form onsubmit={submit}>
      <div class="space-y-1.5" role="radiogroup" aria-label="Node">
        {#each nodes as option (option)}
          <label
            class="flex h-9 cursor-pointer items-center rounded-md px-2.5 text-[0.92rem] has-focus-visible:outline-2 has-focus-visible:outline-accent/85 {node ===
            option
              ? 'bg-white/15 font-semibold'
              : 'bg-field text-gray-400 hover:text-white'}"
          >
            <input type="radio" name="node" value={option} bind:group={node} class="sr-only" />
            <span class="mr-auto truncate">{option}</span>
            {#if app.snapshot?.official.includes(option)}
              <span class="ml-2 shrink-0 text-[0.8rem] font-normal text-gray-400">Sept's node</span>
            {/if}
          </label>
        {/each}
      </div>
      <p class="mt-2.5 text-[0.84rem] text-gray-400">
        Now on {server.node}. Messages and files from the last 30 days move along.
      </p>
      {#if error}<p class="mt-2 text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
      <div class="mt-4 flex justify-end gap-2">
        <Button onclick={onclose}>Cancel</Button>
        <Button type="submit" look="main" disabled={busy}>{busy ? "Moving" : "Move"}</Button>
      </div>
    </form>
  {/if}
</Modal>
