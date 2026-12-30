<script lang="ts">
  import { updates } from "../../lib/updates.svelte";
  import Button from "../ui/Button.svelte";

  const status = $derived(updates.status);
  const busy = $derived(status?.stage === "checking" || status?.stage === "downloading");
</script>

{#if status?.current}
  <div class="flex items-center justify-between gap-4">
    <div class="min-w-0">
      <h2 class="text-[0.92rem]">
        <span class="selectable">Sept {status.current}</span>
        <button
          type="button"
          class="ml-1.5 rounded-sm text-[0.8rem] text-accent hover:underline"
          onclick={() => updates.readNews()}
        >
          What's new
        </button>
      </h2>
      <p class="text-[0.8rem] text-gray-400" role="status">
        {#if status.next && status.fixed}
          Sept can't replace itself where it is now. Move it to your own applications, or get the
          new version yourself.
        {:else if status.stage === "ready"}
          Version {status.next} is ready. It starts the next time you open Sept.
        {:else if status.stage === "downloading"}
          Downloading version {status.next}
        {:else if status.stage === "checking"}
          Looking for updates
        {:else if status.failed}
          Version {status.failed} didn't work here, so you still have this one.
        {:else if updates.checked === "newest"}
          This is the newest version.
        {:else}
          Keeps itself up to date from GitHub.
        {/if}
      </p>
    </div>
    {#if updates.label}
      <Button look="main" onclick={() => updates.install()}>{updates.label}</Button>
    {:else}
      <Button look="main" disabled={busy} onclick={() => updates.check()}>Check now</Button>
    {/if}
  </div>
  {#if updates.checked === "failed" && !status.next && !status.failed}
    <p class="mt-1.5 text-[0.88rem] text-bad" role="alert">{updates.error}</p>
  {/if}
{:else if status}
  <p class="text-[0.92rem] text-gray-300">
    This build isn't a release, so it doesn't update itself.
  </p>
{/if}
