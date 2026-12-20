<script lang="ts">
  import { updates } from "../../lib/updates.svelte";
  import Button from "../ui/Button.svelte";

  const status = $derived(updates.status);
  const checking = $derived(status?.stage === "checking");
</script>

{#if status?.current}
  <div class="flex items-center justify-between gap-4">
    <div class="min-w-0">
      <h2 class="selectable text-[0.92rem]">Sept {status.current}</h2>
      <p class="text-[0.8rem] text-gray-400" role="status">
        {#if status.next && status.fixed}
          Sept can't replace itself where it is now. Move it to your own applications, or get the
          new version yourself.
        {:else if status.stage === "ready"}
          Version {status.next} starts when you restart.
        {:else if status.next}
          Version {status.next} is out.
        {:else if checking}
          Looking for updates
        {:else if updates.checked === "newest"}
          This is the newest version.
        {:else}
          Looks for updates on GitHub while it is open.
        {/if}
      </p>
    </div>
    {#if updates.label}
      <Button
        look="main"
        class="tabular-nums"
        disabled={status.stage === "downloading"}
        onclick={() => updates.install()}
      >
        {updates.label}
      </Button>
    {:else}
      <Button look="main" disabled={checking} onclick={() => updates.check()}>Check now</Button>
    {/if}
  </div>
  {#if updates.checked === "failed" && !status.next}
    <p class="mt-1.5 text-[0.88rem] text-bad" role="alert">{updates.error}</p>
  {/if}
{:else if status}
  <p class="text-[0.92rem] text-gray-300">
    This build isn't a release, so it doesn't update itself.
  </p>
{/if}
