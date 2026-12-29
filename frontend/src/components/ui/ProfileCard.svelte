<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Role } from "../../lib/types";
  import Markdown from "../chat/Markdown.svelte";
  import Avatar from "./Avatar.svelte";
  import Landscape from "./Landscape.svelte";
  import ProfilePicture from "./ProfilePicture.svelte";
  import Swatch from "./Swatch.svelte";

  type Props = {
    /** The member's id. */
    id: string;
    name: string;
    /** Shown instead of what is saved, while it's being written. */
    about?: string;
    roles?: Role[];
    class?: string;
  };
  let { id, name, about, roles = [], class: className = "" }: Props = $props();

  const profile = $derived(app.profiles[id]);
  const text = $derived((about ?? profile?.about ?? "").trim());
</script>

<div class={className}>
  <div class="aspect-[3/1] overflow-hidden">
    {#if profile?.background}
      <ProfilePicture id={profile.background} />
    {:else}
      <Landscape {id} class="opacity-60" />
    {/if}
  </div>
  <div class="px-3 pb-2">
    <Avatar {id} size="4rem" class="-mt-8 ring-4 ring-raised" />
    <p class="mt-1.5 text-[1.05rem] leading-snug font-semibold [overflow-wrap:anywhere]">{name}</p>
    {#if roles.length}
      <ul
        aria-label="Roles"
        class="my-1.5 flex flex-wrap gap-x-3 gap-y-1 text-[0.85rem] text-gray-300"
      >
        {#each roles as { id, name, colour } (id)}
          <li class="flex max-w-full items-center gap-1.5">
            <Swatch {colour} />
            <span class="truncate">{name}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if text}
      <div
        class="scroll-thin mt-0.5 max-h-40 overflow-y-auto text-[0.88rem] [overflow-wrap:anywhere] text-gray-300"
      >
        <Markdown {text} />
      </div>
    {/if}
  </div>
</div>
