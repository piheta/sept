<script lang="ts">
  import { backend } from "../../lib/services";
  import { startOf, timed } from "../../lib/time";
  import type { Plan, Server } from "../../lib/types";
  import Field from "../ui/Field.svelte";
  import Modal from "../ui/Modal.svelte";
  import Form from "./Form.svelte";

  let { server, plan, onclose }: { server: Server; plan?: Plan; onclose: () => void } = $props();

  // Swedish dates look like those of the fields.
  const day = (date: Date) => date.toLocaleDateString("sv");
  const today = day(new Date());
  // svelte-ignore state_referenced_locally
  const start = plan && startOf(plan.start);

  // svelte-ignore state_referenced_locally
  let fields = $state({
    name: plan?.name ?? "",
    day: start ? day(start) : "",
    time: plan && timed(plan.start) ? start!.toLocaleTimeString("sv").slice(0, 5) : "",
    end: plan?.end ?? "",
    channel: plan?.channel ?? "",
  });
  const calls = $derived(server.channels.filter((c) => c.kind === "voice"));

  function save() {
    const { name, day, time, end, channel } = fields;
    return backend.savePlan(server.id, {
      id: "",
      key: "",
      going: [],
      ...plan,
      name: name.trim(),
      start: time ? new Date(`${day}T${time}`).toISOString() : day,
      end: end === day ? "" : end,
      channel,
    });
  }
</script>

<Modal title={plan ? "Edit plan" : "New plan"} {onclose}>
  <Form
    confirm={plan ? "Save" : "Create"}
    ready={!!fields.name.trim() && !!fields.day}
    onsave={save}
    {onclose}
  >
    <Field label="Name" bind:value={fields.name} placeholder="Game night" maxlength={40} focus />
    <div class="grid grid-cols-2 gap-3">
      <Field label="Day" type="date" bind:value={fields.day} min={start ? undefined : today} />
      <Field label="Time (optional)" type="time" bind:value={fields.time} />
      <Field
        label="Last day (optional)"
        type="date"
        bind:value={fields.end}
        min={fields.day || today}
      />
      {#if calls.length}
        <label class="block">
          <span class="mb-1 block text-[0.85rem] text-gray-300">Channel (optional)</span>
          <select
            class="field h-9 w-full cursor-pointer px-2 text-[0.95rem]"
            bind:value={fields.channel}
          >
            <option value=""></option>
            {#each calls as { id, name } (id)}<option value={id}>{name}</option>{/each}
          </select>
        </label>
      {/if}
    </div>
  </Form>
</Modal>
