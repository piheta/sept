<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { colours, rights } from "../../lib/roles";
  import { backend } from "../../lib/services";
  import type { Role, Server } from "../../lib/types";
  import Field from "../ui/Field.svelte";
  import Modal from "../ui/Modal.svelte";
  import Form from "./Form.svelte";

  let { server, role, onclose }: { server: Server; role?: Role; onclose: () => void } = $props();

  // svelte-ignore state_referenced_locally
  const others = server.roles.map((r) => r.colour);
  /** A new one has a colour that no other has, as long as there are some. */
  const free = Object.keys(colours).find((c) => !others.includes(c)) ?? "amber";
  // svelte-ignore state_referenced_locally
  let { name, colour, can } = $state<Role>(role ?? { id: "", name: "", colour: free, can: [] });

  /** Keeps what only newer versions know, unlike `bind:group`. */
  const tick = (what: string, on: boolean) =>
    (can = on ? [...can, what] : can.filter((c) => c !== what));
</script>

<Modal title={role ? "Edit role" : "New role"} {onclose}>
  <Form
    confirm={role ? "Save" : "Create"}
    ready={!!name.trim()}
    onsave={() =>
      backend.saveRole(server.id, { id: role?.id ?? "", name: name.trim(), colour, can })}
    {onclose}
    remove={role && {
      label: "Delete role",
      run: () => (app.dialog = { kind: "delete-role", server: server.id, role }),
    }}
  >
    <Field label="Name" bind:value={name} maxlength={40} focus />
    <div role="radiogroup" aria-label="Colour">
      <p class="mb-1.5 text-[0.85rem] text-gray-300">Colour</p>
      <div class="flex flex-wrap gap-2">
        {#each Object.entries(colours) as [value, shown] (value)}
          <input
            type="radio"
            aria-label={value}
            {value}
            bind:group={colour}
            style:background-color={shown}
            class="size-6 cursor-pointer appearance-none rounded-sm checked:shadow-[0_0_0_2px_#2c313d,0_0_0_4px_#fff]"
          />
        {/each}
      </div>
    </div>
    <div role="group" aria-label="They can">
      <p class="text-[0.85rem] text-gray-300">They can</p>
      {#each Object.entries(rights) as [what, label] (what)}
        <label class="flex cursor-pointer items-center gap-2.5 py-1.5 text-[0.92rem]">
          <input
            type="checkbox"
            checked={can.includes(what)}
            onchange={(e) => tick(what, e.currentTarget.checked)}
            class="size-4 shrink-0 accent-white"
          />
          {label}
        </label>
      {/each}
    </div>
    {#if !role}
      <p class="text-[0.84rem] text-gray-400">Everyone here sees roles and who has them.</p>
    {/if}
  </Form>
</Modal>
