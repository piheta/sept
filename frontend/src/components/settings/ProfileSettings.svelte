<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { copy } from "../../lib/menus";
  import { sizes } from "../../lib/picture";
  import { backend } from "../../lib/services";
  import type { Me } from "../../lib/types";
  import AboutForm from "../ui/AboutForm.svelte";
  import Button from "../ui/Button.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import PictureChoice from "../ui/PictureChoice.svelte";
  import ProfileCard from "../ui/ProfileCard.svelte";

  let { me }: { me: Me } = $props();

  const pictures = [
    { part: "picture", label: "Picture" },
    { part: "background", label: "Background" },
  ] as const;

  // svelte-ignore state_referenced_locally
  let name = $state(me.name);
  // svelte-ignore state_referenced_locally
  let about = $state(me.profile.about);
</script>

<div class="flex flex-wrap items-start gap-x-5 gap-y-3">
  <ProfileCard
    id={me.key}
    name={name.trim() || me.name}
    {about}
    class="card w-72 max-w-full overflow-hidden bg-raised"
  />
  <div class="space-y-3">
    {#each pictures as { part, label } (part)}
      <PictureChoice
        {label}
        what="your {part}"
        size={sizes[part]}
        shown={!!me.profile[part]}
        onpick={(...picked) => backend.setPicture(part, ...picked)}
      />
    {/each}
  </div>
</div>

<AboutForm
  saved={{ name: me.name, about: me.profile.about }}
  bind:name
  bind:about
  label="About me"
  maxlength={32}
  onsave={async (name, about) => {
    if (name !== me.name) await backend.setName(name);
    if (about !== me.profile.about) await backend.setAbout(about);
  }}
/>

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

<h2 class="mt-4 mb-1 text-[0.85rem] text-gray-300">Your ID</h2>
<div class="field flex items-center gap-2 py-1 pr-1 pl-2.5">
  <code class="selectable min-w-0 flex-1 font-mono text-[0.78rem] break-all">{me.key}</code>
  <IconButton icon="copy" label="Copy your ID" size="sm" onclick={() => copy("ID", me.key)} />
</div>
<p class="mt-1 text-[0.84rem] text-gray-400">
  This is who you are in Sept. Anyone can use the same name and picture as someone else, so compare
  IDs when it matters.
</p>
