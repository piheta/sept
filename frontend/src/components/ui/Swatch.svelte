<script lang="ts">
  import { colours } from "../../lib/roles";

  /** Shows the colour of a role, beside its name. */
  let { colour }: { colour: string } = $props();
</script>

<span
  class="size-3.5 shrink-0 rounded-[0.25rem] bg-gray-500"
  style:background-color={colours[colour]}
></span>
