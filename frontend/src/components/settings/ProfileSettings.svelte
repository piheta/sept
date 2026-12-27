<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { writing } from "../../lib/drafts.svelte";
  import { copy } from "../../lib/menus";
  import { shrink, sizes } from "../../lib/picture";
  import { backend } from "../../lib/services";
  import type { Me } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Field from "../ui/Field.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import ProfileCard from "../ui/ProfileCard.svelte";

  let { me }: { me: Me } = $props();

  /** As in Go. */
  const MAX_ABOUT = 300;
  const parts = [
    { part: "picture", label: "Picture" },
    { part: "background", label: "Background" },
  ] as const;
  type Part = (typeof parts)[number]["part"];

  // svelte-ignore state_referenced_locally
  let name = $state(me.name);
  // svelte-ignore state_referenced_locally
  let about = $state(me.profile.about);
  let busy = $state(false);

  // Counted like Go does, where an emoji is one character.
  const length = $derived([...about.trim()].length);
  const renamed = $derived(!!name.trim() && name.trim() !== me.name);
  const rewritten = $derived(about.trim() !== me.profile.about);
  writing(() => renamed || rewritten);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    await app.attempt("Couldn't save your profile", async () => {
      if (renamed) await backend.setName(name.trim());
      if (rewritten) await backend.setAbout(about.trim());
    });
    busy = false;
  }

  async function choose(part: Part, input: HTMLInputElement) {
    const file = input.files?.[0];
    input.value = ""; // so that the same file can be chosen again
    if (!file) return;
    const gif = file.type === "image/gif" ? file : undefined;
    await app.attempt(`Couldn't change your ${part}`, async () =>
      backend.setPicture(part, await shrink(file, sizes[part]), gif),
    );
  }

  const remove = (part: Part) =>
    app.attempt(`Couldn't remove your ${part}`, () => backend.setPicture(part, null));
</script>

<div class="flex flex-wrap items-start gap-x-5 gap-y-3">
  <ProfileCard
    id={me.key}
    name={name.trim() || me.name}
    {about}
    class="card w-72 max-w-full overflow-hidden bg-raised"
  />
  <div class="space-y-3">
    {#each parts as { part, label } (part)}
      <div>
        <h2 class="mb-1 text-[0.85rem] text-gray-300">{label}</h2>
        <label
          class="inline-flex h-8 cursor-pointer items-center rounded-md bg-white/12 px-3.5 text-[0.9rem] shadow-[var(--edge)] transition-colors hover:bg-white/18 has-focus-visible:outline-2 has-focus-visible:outline-accent/85"
        >
          Choose
          <input
            type="file"
            accept="image/*"
            class="sr-only"
            aria-label="Choose a {part}"
            onchange={(e) => choose(part, e.currentTarget)}
          />
        </label>
        {#if me.profile[part]}
          <Button aria-label="Remove your {part}" onclick={() => remove(part)}>Remove</Button>
        {/if}
      </div>
    {/each}
  </div>
</div>

<form class="mt-4 space-y-3" onsubmit={save}>
  <Field label="Name" bind:value={name} maxlength={32} />
  <label class="block">
    <span class="mb-1 flex justify-between text-[0.85rem] text-gray-300">
      About me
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
      disabled={busy || length > MAX_ABOUT || !name.trim() || (!renamed && !rewritten)}
    >
      Save
    </Button>
  </div>
</form>

<h2 class="mt-3 mb-1 text-[0.85rem] text-gray-300">Your devices</h2>
<ul class="space-y-1">
  {#each me.devices as device (device.key)}
    <li class="flex h-9 items-center gap-2 rounded-md bg-field pr-1.5 pl-2.5 text-[0.92rem]">
      <span class="mr-auto truncate">{device.name}</span>
      {#if device.key === me.device}
        <span class="shrink-0 pr-1 text-[0.8rem] text-gray-400">This one</span>
      {:else}
        <IconButton
          icon="x"
          label="Remove {device.name}"
          size="sm"
          onclick={() => (app.dialog = { kind: "remove-device", device })}
        />
      {/if}
    </li>
  {/each}
</ul>
<div class="mt-2 flex flex-wrap justify-between gap-2">
  <Button look="glass" onclick={() => (app.dialog = { kind: "add-device" })}>Add a device</Button>
  <Button class="text-gray-400" onclick={() => (app.dialog = { kind: "erase" })}>
    Delete everything on this device
  </Button>
</div>

<h2 class="mt-4 mb-1 text-[0.85rem] text-gray-300">Public key</h2>
<div class="field flex items-center gap-2 py-1 pr-1 pl-2.5">
  <code class="selectable min-w-0 flex-1 font-mono text-[0.78rem] break-all">{me.key}</code>
  <IconButton
    icon="copy"
    label="Copy public key"
    size="sm"
    onclick={() => copy("public key", me.key)}
  />
</div>
<p class="mt-1 text-[0.84rem] text-gray-400">
  This is who you are in Sept. Anyone can use the same name and picture as someone else, so compare
  keys when it matters.
</p>
