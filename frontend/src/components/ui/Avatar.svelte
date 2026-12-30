<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import Landscape from "./Landscape.svelte";
  import ProfilePicture from "./ProfilePicture.svelte";

  type Props = {
    /** The member's id. */
    id: string;
    size?: string;
    speaking?: boolean;
    class?: string;
  };
  let { id, size = "2.5rem", speaking = false, class: className = "" }: Props = $props();

  const picture = $derived(app.profiles[id]?.picture);
</script>

<span
  class="relative block shrink-0 {className}"
  style:width={size}
  style:height={size}
  style:border-radius="max(3px, 26%)"
>
  <!-- The outline touches the picture: a gap would look uneven next to dark ones. Behind
    the picture it has the same colour, in case the two aren't on the same pixels. -->
  <span
    class="block aspect-square overflow-hidden rounded-[inherit] transition-shadow duration-100 {speaking
      ? 'bg-ok shadow-[0_0_0_2px_var(--color-ok)]'
      : ''}"
  >
    {#if picture}
      <ProfilePicture id={picture} />
    {:else}
      <Landscape {id} />
    {/if}
  </span>
</span>
