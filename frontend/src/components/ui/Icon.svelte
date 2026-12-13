<script lang="ts">
  import { icons, type IconName } from "../../lib/icons";

  let {
    name,
    size = "1em",
    class: className = "",
  }: { name: IconName; size?: string; class?: string } = $props();
</script>

<svg
  class="shrink-0 {className}"
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="2"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  {#each icons[name] as d (d)}<path {d} />{/each}
</svg>
