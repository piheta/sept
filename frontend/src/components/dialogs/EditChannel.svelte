<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { onlyThey, rolesIn } from "../../lib/roles";
  import { backend } from "../../lib/services";
  import type { Channel, ChannelKind, Server } from "../../lib/types";
  import Field from "../ui/Field.svelte";
  import Icon from "../ui/Icon.svelte";
  import Modal from "../ui/Modal.svelte";
  import Form from "./Form.svelte";
  import RoleChoice from "./RoleChoice.svelte";

  type Props = { server: Server; channel?: Channel; onclose: () => void };
  let { server, channel, onclose }: Props = $props();

  // svelte-ignore state_referenced_locally
  let kind = $state<ChannelKind>(channel?.kind ?? "text");
  /** What is different here. The rest is as the channel is now, as others can change it meanwhile. */
  let changed = $state.raw<Partial<Pick<Channel, "name" | "write">>>({});
  const now = $derived(server.channels.find((c) => c.id === channel?.id) ?? channel);
  const { name, write } = $derived({ name: "", write: null, ...now, ...changed });

  async function save() {
    const text = kind === "text"; // nobody writes in the others
    const who = text ? write : null;
    const id = await backend.saveChannel(server.id, channel?.id ?? "", name.trim(), kind, who);
    if (!channel && text) app.open(server.id, id);
  }
</script>

<Modal title={channel ? "Edit channel" : "New channel"} {onclose}>
  <Form
    confirm={channel ? "Save" : "Create"}
    ready={!!name.trim()}
    onsave={save}
    {onclose}
    remove={channel && {
      label: "Delete channel",
      run: () => (app.dialog = { kind: "delete-channel", server: server.id, channel }),
    }}
  >
    {#if !channel}
      <div class="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Channel type">
        {#each [["text", "hash", "Text"], ["voice", "volume", "Voice"]] as const as [value, icon, label] (value)}
          <label
            class="flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-md text-[0.92rem] has-focus-visible:outline-2 has-focus-visible:outline-accent/85 {kind ===
            value
              ? 'bg-white/15 font-semibold'
              : 'bg-field text-gray-400 hover:text-white'}"
          >
            <input type="radio" name="kind" {value} bind:group={kind} class="sr-only" />
            <Icon name={icon} />
            {label}
          </label>
        {/each}
      </div>
    {/if}
    <Field
      label="Name"
      bind:value={() => name, (name) => (changed = { ...changed, name })}
      maxlength={40}
      focus
    />
    {#if kind === "text"}
      <RoleChoice
        label="Who can write"
        {server}
        bind:roles={() => write, (write) => (changed = { ...changed, write })}
      />
      {#if write && !rolesIn(server, write).length}
        <p class="text-[0.84rem] text-gray-400">{onlyThey(server, write)}</p>
      {/if}
    {/if}
  </Form>
</Modal>
