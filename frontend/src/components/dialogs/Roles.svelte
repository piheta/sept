<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { arrangedRoles, dragRole } from "../../lib/arrange.svelte";
  import { roleMenu } from "../../lib/menus";
  import { justDropped } from "../../lib/press";
  import { colours, having, headcount } from "../../lib/roles";
  import type { Role, Server } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";
  import Swatch from "../ui/Swatch.svelte";

  let { server, onclose }: { server: Server; onclose: () => void } = $props();

  const edit = (role?: Role) => (app.dialog = { kind: "role", server: server.id, role });
</script>

<Modal title="Roles" {onclose}>
  {#if server.roles.length}
    <ul class="card bg-field p-1">
      {#each arrangedRoles(server) as role (role.id)}
        <!-- While dragged, the row is lifted above the others. See arrange.svelte.ts. -->
        <li
          data-role={role.id}
          class="rounded-md transition-[background-color,box-shadow] duration-150 data-lifted:floating data-lifted:relative data-lifted:z-10"
        >
          <button
            type="button"
            class="flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-[0.95rem] hover:bg-hover"
            onpointerdown={(e) => dragRole(e, server, role)}
            onclick={() => justDropped() || edit(role)}
            oncontextmenu={(e) => roleMenu(e, server, role)}
          >
            <Swatch colour={role.colour} />
            <span class="truncate" style:color={colours[role.colour]}>{role.name}</span>
            <span class="ml-auto shrink-0 text-[0.85rem] text-gray-400 tabular-nums">
              {headcount(having(server, role.id))}
            </span>
          </button>
        </li>
      {/each}
    </ul>
    <p class="mt-2.5 text-[0.84rem] text-gray-400">
      Drag to change the order. Names take the colour of the first role someone has.
    </p>
  {/if}
  <div class="mt-4 flex justify-end">
    <Button look="glass" onclick={() => edit()}>New role</Button>
  </div>
</Modal>
