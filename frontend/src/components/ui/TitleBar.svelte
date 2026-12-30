<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { frame, type Command } from "../../lib/frame.svelte";
  import { isWindows } from "../../lib/platform";
  import Wordmark from "./Wordmark.svelte";

  const buttons = $derived<{ label: string; run: Command; d: string }[]>([
    { label: "Minimize", run: "Minimise", d: "M0 5.5h10" },
    frame.maximised
      ? { label: "Restore", run: "ToggleMaximise", d: "M.5 2.5h7v7h-7zM2.5 2.5v-2h7v7h-2" }
      : { label: "Maximize", run: "ToggleMaximise", d: "M.5.5h9v9h-9z" },
    { label: "Close window", run: "Close", d: "m.5.5 9 9m0-9-9 9" },
  ]);
</script>

<!-- That of the window, which has none of its own on Windows. Dialogs bring one along, as
     nothing outside of them can be clicked. It takes no focus, like one of Windows. -->
{#if isWindows}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="drag fixed inset-x-0 top-0 z-40 flex h-(--bar) justify-end overflow-hidden"
    onmousedown={(e) => e.preventDefault()}
    ondblclick={(e) => e.target === e.currentTarget && frame.run("ToggleMaximise")}
  >
    {#if app.me}<Wordmark class="mr-auto ml-3" />{/if}
    {#each buttons as { label, run, d } (run)}
      <button
        type="button"
        tabindex="-1"
        aria-label={label}
        class="no-drag flex h-full w-11.5 cursor-default! items-center justify-center text-gray-300 hover:text-white {run ===
        'Close'
          ? 'hover:bg-[#c42b1c] active:bg-[#c42b1c]/80'
          : 'hover:bg-white/10 active:bg-white/6'}"
        onclick={() => frame.run(run)}
      >
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor">
          <path {d} />
        </svg>
      </button>
    {/each}
  </div>
{/if}
