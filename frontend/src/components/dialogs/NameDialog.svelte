<script lang="ts">
  import { reason } from "../../lib/reason";
  import type { ChannelKind } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Field from "../ui/Field.svelte";
  import Icon from "../ui/Icon.svelte";
  import Modal from "../ui/Modal.svelte";

  type Props = {
    title: string;
    confirm: string;
    initial?: string;
    /** Set to let the person choose text or voice. */
    kind?: ChannelKind;
    onsave: (name: string, kind: ChannelKind) => Promise<unknown>;
    onclose: () => void;
  };
  let { title, confirm, initial = "", kind: initialKind, onsave, onclose }: Props = $props();

  // svelte-ignore state_referenced_locally
  let name = $state(initial);
  // svelte-ignore state_referenced_locally
  let kind = $state<ChannelKind>(initialKind ?? "text");
  let busy = $state(false);
  let error = $state("");

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!name.trim() || busy) return;
    busy = true;
    try {
      await onsave(name.trim(), kind);
      onclose();
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<Modal {title} {onclose}>
  <form class="space-y-3" onsubmit={submit}>
    {#if initialKind}
      <div class="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Channel type">
        {#each [["text", "hash", "Text"], ["voice", "volume", "Voice"]] as const as [value, icon, label] (value)}
          <label
            class="flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-md text-[0.92rem] has-focus-visible:outline-2 has-focus-visible:outline-sky-200/75 {kind ===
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
    <Field label="Name" bind:value={name} maxlength={40} focus />
    {#if error}<p class="text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
    <div class="flex justify-end gap-2 pt-1">
      <Button onclick={onclose}>Cancel</Button>
      <Button type="submit" look="main" disabled={!name.trim() || busy}>{confirm}</Button>
    </div>
  </form>
</Modal>
