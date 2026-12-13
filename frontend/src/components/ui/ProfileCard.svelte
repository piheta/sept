<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import Markdown from "../chat/Markdown.svelte";
  import Avatar from "./Avatar.svelte";
  import Landscape from "./Landscape.svelte";
  import ProfilePicture from "./ProfilePicture.svelte";

  type Props = {
    /** The member's public key. */
    id: string;
    name: string;
    /** Shown instead of what is saved, while it's being written. */
    about?: string;
    class?: string;
  };
  let { id, name, about, class: className = "" }: Props = $props();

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
    <Avatar {id} size="4rem" class="-mt-8 rounded-[14%] ring-4 ring-raised" />
    <p class="mt-1.5 text-[1.05rem] leading-snug font-semibold [overflow-wrap:anywhere]">{name}</p>
    {#if text}
      <div
        class="scroll-thin mt-0.5 max-h-40 overflow-y-auto text-[0.88rem] [overflow-wrap:anywhere] text-gray-300"
      >
        <Markdown {text} />
      </div>
    {/if}
  </div>
</div>
