<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { writing } from "../../lib/drafts.svelte";
  import Button from "./Button.svelte";
  import Field from "./Field.svelte";

  /** The name of a person or a server, and what they say about themselves. */
  type Props = {
    saved: { name: string; about: string };
    name?: string;
    about?: string;
    /** What the text is called. */
    label: string;
    maxlength: number;
    focus?: boolean;
    onsave: (name: string, about: string) => Promise<unknown>;
  };
  let {
    saved,
    name = $bindable(saved.name),
    about = $bindable(saved.about),
    label,
    maxlength,
    focus,
    onsave,
  }: Props = $props();

  /** As in Go. */
  const MAX_ABOUT = 300;
  let busy = $state(false);

  // Counted like Go does, where an emoji is one character.
  const length = $derived([...about.trim()].length);
  const changed = $derived(
    (!!name.trim() && name.trim() !== saved.name) || about.trim() !== saved.about,
  );
  writing(() => changed);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    await app.attempt("Couldn't save", () => onsave(name.trim(), about.trim()));
    busy = false;
  }
</script>

<form class="mt-4 space-y-3" onsubmit={save}>
  <Field label="Name" bind:value={name} {maxlength} {focus} />
  <label class="block">
    <span class="mb-1 flex justify-between text-[0.85rem] text-gray-300">
      {label}
      <span class="tabular-nums {length > MAX_ABOUT ? 'text-bad' : 'text-gray-400'}">
        {length}/{MAX_ABOUT}
      </span>
    </span>
    <span class="field block">
      <textarea
        bind:value={about}
        rows="3"
        class="scroll-thin block w-full resize-none bg-transparent px-2.5 py-1.5 text-[0.95rem]"
      ></textarea>
    </span>
  </label>
  <div class="flex justify-end">
    <Button
      type="submit"
      look="main"
      disabled={busy || length > MAX_ABOUT || !name.trim() || !changed}
    >
      Save
    </Button>
  </div>
</form>
