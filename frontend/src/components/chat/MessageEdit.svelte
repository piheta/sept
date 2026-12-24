<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { usePane } from "../../lib/pane";
  import { decodeMentions, encodeMentions } from "../../lib/editor";
  import { writing } from "../../lib/drafts.svelte";
  import { backend } from "../../lib/services";
  import type { Message } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Editor from "./Editor.svelte";

  type Props = { server: string; message: Message; onremove: () => void; onclose: () => void };
  let { server, message, onremove, onclose }: Props = $props();
  const pane = usePane();

  const chosen = new Map<string, string>();
  // Later changes to the message must not overwrite what is being typed.
  // svelte-ignore state_referenced_locally
  let draft = $state(decodeMentions(message.text, chosen));
  writing(() => true);

  async function save() {
    const text = encodeMentions(draft.trim(), pane.server?.members ?? [], chosen);
    if (!text && !message.files.length) return onremove();
    const unchanged = text === message.text;
    const edit = () => backend.edit(server, message.id, text);
    if (unchanged || (await app.attempt("Couldn't save the edit", edit))) onclose();
  }
</script>

<div class="field my-1 px-2.5 py-1.5">
  <Editor
    bind:value={draft}
    {chosen}
    focus
    label="Edit message"
    maxHeight="max-h-[40vh]"
    onsubmit={save}
    oncancel={onclose}
  />
</div>
<div class="mb-1 flex gap-1.5">
  <Button small look="main" onclick={save}>Save</Button>
  <Button small onclick={onclose}>Cancel</Button>
</div>
