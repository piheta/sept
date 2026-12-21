<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Field from "../ui/Field.svelte";
  import Modal from "../ui/Modal.svelte";
  import NeedsNode from "./NeedsNode.svelte";

  let { tab: initial, onclose }: { tab: "create" | "join"; onclose: () => void } = $props();

  // svelte-ignore state_referenced_locally
  let tab = $state(initial);
  let name = $state("");
  let invite = $state("");
  let busy = $state(false);
  let error = $state("");

  const ready = $derived(tab === "create" ? !!name.trim() : !!invite.trim());
  const stuck = $derived(tab === "create" && !app.snapshot?.canCreate);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!ready || busy) return;
    busy = true;
    error = "";
    try {
      const id =
        tab === "create"
          ? await backend.createServer(name.trim())
          : await backend.joinServer(invite.trim());
      onclose();
      app.openServer(id);
      if (tab === "create") app.dialog = { kind: "invite", server: id };
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<Modal title="Add a server" {onclose}>
  <div
    class="mb-4 flex gap-1 rounded-lg bg-black/16 p-1 shadow-[inset_0_1px_2px_rgb(0_0_0/0.25)]"
    role="tablist"
  >
    {#each [["create", "Create"], ["join", "Join"]] as const as [id, label] (id)}
      <button
        type="button"
        role="tab"
        aria-selected={tab === id}
        class="h-7 flex-1 rounded-md text-[0.9rem] {tab === id
          ? 'bg-white/12 font-semibold shadow-[var(--edge)]'
          : 'text-gray-400 hover:text-white'}"
        onclick={() => {
          tab = id;
          error = "";
        }}
      >
        {label}
      </button>
    {/each}
  </div>

  {#if stuck}
    <NeedsNode {onclose}>There is no node yet to put your server on.</NeedsNode>
  {:else}
    <form class="space-y-3" onsubmit={submit}>
      {#if tab === "create"}
        <Field label="Name" bind:value={name} placeholder="Friday games" maxlength={40} focus />
      {:else}
        <Field
          label="Invite"
          bind:value={invite}
          placeholder="sept:"
          hint="Ask someone in the server for one."
          focus
        />
      {/if}
      {#if error}<p class="text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
      <div class="flex justify-end gap-2 pt-1">
        <Button onclick={onclose}>Cancel</Button>
        <Button type="submit" look="main" disabled={!ready || busy}>
          {busy ? "Connecting" : tab === "create" ? "Create" : "Join"}
        </Button>
      </div>
    </form>
  {/if}
</Modal>
