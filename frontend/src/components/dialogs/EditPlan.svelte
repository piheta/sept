<script lang="ts">
  import { backend } from "../../lib/services";
  import { isoDay, startOf, timed } from "../../lib/time";
  import type { Plan, Server } from "../../lib/types";
  import Choice from "../ui/Choice.svelte";
  import DayField from "../ui/DayField.svelte";
  import Field from "../ui/Field.svelte";
  import Modal from "../ui/Modal.svelte";
  import TimeField from "../ui/TimeField.svelte";
  import Form from "./Form.svelte";

  let { server, plan, onclose }: { server: Server; plan?: Plan; onclose: () => void } = $props();

  const today = isoDay(new Date());
  // svelte-ignore state_referenced_locally
  const start = plan && startOf(plan.start);

  // svelte-ignore state_referenced_locally
  let fields = $state({
    name: plan?.name ?? "",
    day: start ? isoDay(start) : "",
    time: plan && timed(plan.start) ? start!.toLocaleTimeString("sv").slice(0, 5) : "",
    end: plan?.end ?? "",
    channel: plan?.channel ?? "",
  });
  /** The first day can be after the last one by now. */
  const end = $derived(fields.end > fields.day ? fields.end : "");
  const calls = $derived(server.channels.filter((c) => c.kind === "voice"));

  function save() {
    const { name, day, time, channel } = fields;
    return backend.savePlan(server.id, {
      id: "",
      key: "",
      going: [],
      ...plan,
      name: name.trim(),
      start: time ? new Date(`${day}T${time}`).toISOString() : day,
      end,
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
      <DayField
        label="Day"
        empty="Pick a day"
        bind:value={fields.day}
        min={start ? undefined : today}
      />
      <TimeField label="Time (optional)" bind:value={fields.time} />
      <DayField
        label="Last day (optional)"
        empty="The same day"
        optional
        bind:value={() => end, (day) => (fields.end = day)}
        min={fields.day || today}
      />
      {#if calls.length}
        <Choice
          label="Channel (optional)"
          options={[
            { value: "", label: "None" },
            ...calls.map((c) => ({ value: c.id, label: c.name })),
          ]}
          value={fields.channel}
          onpick={(id) => (fields.channel = id)}
        />
      {/if}
    </div>
  </Form>
</Modal>
