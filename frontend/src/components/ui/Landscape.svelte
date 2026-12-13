<script lang="ts">
  import { avatarArt } from "../../lib/avatar";

  /** The picture everyone has from the start, drawn from their public key. */
  let { id, class: className = "" }: { id: string; class?: string } = $props();

  const art = $derived(avatarArt(id));
</script>

<svg
  viewBox="0 0 40 40"
  preserveAspectRatio="xMidYMid slice"
  class="size-full {className}"
  aria-hidden="true"
>
  <rect width="40" height="40" fill={art.sky} />
  <circle cx={art.disc.x} cy={art.disc.y} r={art.disc.r} fill={art.disc.fill} />
  {#each art.hills as hill, i (i)}<path d={hill.d} fill={hill.fill} />{/each}
</svg>
