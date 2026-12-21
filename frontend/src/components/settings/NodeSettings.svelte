<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Field from "../ui/Field.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Toggle from "../ui/Toggle.svelte";

  const nodes = $derived(app.snapshot?.nodes ?? []);

  const goes = $derived(
    !nodes.length
      ? "New servers go on Sept's own node. Add yours to use that instead."
      : app.snapshot?.onlyOwn
        ? "New servers go on the first one that works."
        : "New servers go on the first one that works, or else on Sept's own.",
  );

  let address = $state("");
  let busy = $state(false);
  let error = $state("");

  async function add(e: SubmitEvent) {
    e.preventDefault();
    if (!address.trim() || busy) return;
    busy = true;
    error = "";
    try {
      await backend.addNode(address.trim());
      address = "";
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }

  const change = (action: () => Promise<void>) => app.attempt("Couldn't change your nodes", action);
</script>

<div class="mt-2 border-t border-line pt-3">
  <h2 class="text-[0.92rem]">Your nodes</h2>
  <p class="text-[0.8rem] text-gray-400">{goes}</p>

  {#if nodes.length}
    <ul class="mt-2 space-y-1">
      {#each nodes as node, i (node)}
        <li class="flex h-9 items-center gap-1 rounded-md bg-field pr-1.5 pl-2.5 text-[0.92rem]">
          <span class="selectable mr-auto truncate">{node}</span>
          {#if i > 0}
            <IconButton
              icon="arrow-up"
              label="Use {node} first"
              size="sm"
              onclick={() => change(() => backend.preferNode(node))}
            />
          {/if}
          <IconButton
            icon="x"
            label="Remove {node}"
            size="sm"
            onclick={() => change(() => backend.removeNode(node))}
          />
        </li>
      {/each}
    </ul>
  {/if}

  <form class="mt-2 flex items-end gap-2" onsubmit={add}>
    <div class="min-w-0 flex-1">
      <Field label="Address" bind:value={address} placeholder="node.example.com or token@address" />
    </div>
    <Button type="submit" look="main" class="mb-0.5" disabled={!address.trim() || busy}>
      {busy ? "Checking" : "Add"}
    </Button>
  </form>
  {#if error}<p class="mt-1.5 text-[0.88rem] text-bad" role="alert">{error}</p>{/if}

  {#if nodes.length}
    <div class="mt-2">
      <Toggle
        label="Only use my nodes"
        hint="New servers never go on someone else's, even if yours are down"
        checked={app.snapshot?.onlyOwn ?? false}
        onchange={(on) => change(() => backend.onlyOwnNodes(on))}
      />
    </div>
  {/if}
</div>
