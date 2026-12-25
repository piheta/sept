<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { backend } from "../../lib/services";
  import type { Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Confirm from "./Confirm.svelte";

  let { server, person, onclose }: { server: Server; person: string; onclose: () => void } =
    $props();

  const name = $derived(app.nameOf(person, server));
  // Someone with Sept on two computers is in here twice, and removing one leaves the other.
  const namesakes = $derived(
    server.members.filter((m) => !m.owner && m.key !== person && m.name === name),
  );
  let also = $state<string[]>([]);

  async function remove() {
    const more = namesakes.length > also.length;
    await backend.newKey(server.id, [...server.removed.map((m) => m.key), person, ...also]);
    const text = more ? `Another ${name} is still in` : `${name} is out of`;
    app.toast("info", "Removed", `${text} ${server.name}.`);
  }
</script>

<Confirm title="Remove {name} from {server.name}?" confirm="Remove" onconfirm={remove} {onclose}>
  <div class="flex items-center gap-3">
    <Avatar id={person} />
    <p>
      They lose access for good, and their copy of the messages is deleted. Old invites stop
      working.
    </p>
  </div>
  {#each namesakes as { key } (key)}
    <label class="mt-3 flex cursor-pointer items-center gap-2.5 rounded-md bg-field px-2.5 py-1.5">
      <input type="checkbox" value={key} bind:group={also} class="size-4 shrink-0 accent-live" />
      <Avatar id={key} size="1.5rem" />
      <span class="min-w-0 break-words">Also remove the other {name}</span>
    </label>
  {/each}
</Confirm>
