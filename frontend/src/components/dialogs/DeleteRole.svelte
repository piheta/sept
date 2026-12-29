<script lang="ts">
  import { inWords } from "../../lib/lists";
  import { having, headcount, rolesIn } from "../../lib/roles";
  import { backend } from "../../lib/services";
  import type { Role, Server } from "../../lib/types";
  import Confirm from "./Confirm.svelte";

  let { server, role, onclose }: { server: Server; role: Role; onclose: () => void } = $props();

  const people = $derived(having(server, role.id));
  /** The channels that nobody but the owner can write in then. */
  const closed = $derived(
    server.channels.filter(({ write }) => {
      const roles = rolesIn(server, write ?? []);
      return roles.length === 1 && roles[0].id === role.id;
    }),
  );
</script>

<Confirm
  title="Delete {role.name}?"
  confirm="Delete role"
  onconfirm={() => backend.deleteRole(server.id, role.id)}
  {onclose}
>
  {#if people}
    {headcount(people)}
    {people > 1 ? "lose" : "loses"} it. What they did stays.
  {:else}
    Nobody has it.
  {/if}
  {#if closed.length}
    Then only you can write in {inWords(closed.map((c) => c.name))}.
  {/if}
</Confirm>
