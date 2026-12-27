<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { backend } from "../../lib/services";
  import type { Device } from "../../lib/types";
  import Confirm from "./Confirm.svelte";

  /** Without a device, it's about all others. */
  let { device, onclose }: { device: Device | null; onclose: () => void } = $props();

  /** What a device added, and what that added, but not this one. */
  const addedBy = ({ key }: Device): Device[] =>
    app
      .me!.devices.filter((d) => d.by === key && d.key !== app.me!.device)
      .flatMap((d) => [d, ...addedBy(d)]);
  const added = $derived(device ? addedBy(device) : []);
  let also = $state(false);

  function remove() {
    const all = device ? [device, ...(also ? added : [])] : app.me!.devices;
    return backend.removeDevices(all.map((d) => d.key).filter((key) => key !== app.me!.device));
  }
</script>

<Confirm
  title="Remove {device ? device.name : 'your other devices'}?"
  confirm="Remove"
  onconfirm={remove}
  {onclose}
>
  {device ? "It" : "They"} can't read or write as you any more. Old invites to your servers stop working.
  {#if !device}
    Add those again that you still have.
  {/if}
  {#if added.length}
    <label class="mt-3 flex cursor-pointer items-center gap-2.5 rounded-md bg-field px-2.5 py-1.5">
      <input type="checkbox" bind:checked={also} class="size-4 shrink-0 accent-live" />
      <span class="line-clamp-3 min-w-0 break-words">
        Also remove {added.map((d) => d.name).join(", ")}, which it added
      </span>
    </label>
  {/if}
</Confirm>
