<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { personMenu } from "../../lib/menus";
  import { call } from "../../lib/services";
  import type { Participant } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";

  let { person, small = false }: { person: Participant; small?: boolean } = $props();
  const speaking = $derived(!!call.speaking[person.session]);
</script>

<button
  type="button"
  aria-label="{app.nameOf(person.key, app.callServer)}{person.deafened
    ? ', deafened'
    : person.muted
      ? ', muted'
      : ''}"
  aria-haspopup="menu"
  class="card relative flex size-full items-center justify-center bg-panel transition-shadow duration-100 hover:bg-lift {speaking
    ? 'shadow-[inset_0_0_0_2px_var(--color-ok),inset_0_0_16px_rgb(52_211_153/0.28)]'
    : ''}"
  onclick={(e) => personMenu(e, person.key, app.callServer)}
  oncontextmenu={(e) => personMenu(e, person.key, app.callServer)}
>
  <Avatar
    id={person.key}
    size={small ? "2rem" : "clamp(2rem, 32%, 5.5rem)"}
    class={small ? "mb-4" : "!h-auto"}
  />
  <span
    class="absolute bottom-1 left-1 flex max-w-[calc(100%-0.5rem)] items-center gap-1 rounded-md bg-black/35 px-1.5 text-[0.78rem] leading-5"
  >
    {#if person.deafened}<Icon name="headphones-off" class="text-bad" />
    {:else if person.muted}<Icon name="mic-off" class="text-bad" />{/if}
    <span class="truncate">{app.nameOf(person.key, app.callServer)}</span>
  </span>
</button>
