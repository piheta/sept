<script lang="ts">
  import type { Server } from "../../lib/types";
  import Icon from "../ui/Icon.svelte";
  import Swatch from "../ui/Swatch.svelte";

  type Props = {
    label: string;
    server: Server;
    /** The ids of those chosen, or null for everyone. */
    roles: string[] | null;
  };
  let { label, server, roles = $bindable() }: Props = $props();

  const pick = (id: string) =>
    (roles = roles?.includes(id) ? roles.filter((r) => r !== id) : [...(roles ?? []), id]);
</script>

{#snippet chip(name: string, on: boolean, onclick: () => void, colour?: string)}
  <button
    type="button"
    aria-pressed={on}
    class="flex h-7 max-w-full items-center gap-1.5 rounded-md px-2.5 text-[0.88rem] {on
      ? 'bg-white/15'
      : 'bg-field text-gray-400 hover:text-white'}"
    {onclick}
  >
    {#if colour !== undefined}
      <span class="flex {on ? '' : 'opacity-60'}"><Swatch {colour} /></span>
    {/if}
    <span class="truncate">{name}</span>
    {#if on}<Icon name="check" />{/if}
  </button>
{/snippet}

<div role="group" aria-label={label}>
  <p class="mb-1 text-[0.85rem] text-gray-300">{label}</p>
  <div class="flex flex-wrap gap-1.5">
    {@render chip("Everyone", !roles, () => (roles = null))}
    {#each server.roles as { id, name, colour } (id)}
      {@render chip(name, !!roles?.includes(id), () => pick(id), colour)}
    {/each}
  </div>
</div>
