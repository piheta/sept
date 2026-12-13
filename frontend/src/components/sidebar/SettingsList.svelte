<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { settingsPages } from "../../lib/settings";
  import Row from "./Row.svelte";
  import Section from "./Section.svelte";
</script>

<Section id="settings" title="Settings">
  {#snippet children(open)}
    <ul class="ml-2">
      {#each settingsPages as { id, label } (id)}
        {const selected = $derived(app.section === id)}
        {#if open || selected}
          <li><Row {selected} class="pl-2" onclick={() => app.openSettings(id)}>{label}</Row></li>
        {/if}
      {/each}
    </ul>
  {/snippet}
</Section>
