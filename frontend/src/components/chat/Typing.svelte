<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { usePane } from "../../lib/pane";

  const pane = usePane();
  const text = $derived.by(() => {
    const names = app.typingIn(pane);
    if (!names.length) return "";
    if (names.length > 3) return "Several people are typing";
    return `${new Intl.ListFormat().format(names)} ${names.length === 1 ? "is" : "are"} typing`;
  });
</script>

<p
  class="pointer-events-none absolute -top-5.5 left-3 z-10 flex h-5 items-center gap-1.5 text-[0.78rem] text-gray-300"
  aria-live="polite"
>
  {#if text}
    <span class="flex gap-0.5 rounded-full bg-raised px-1.5 py-1" aria-hidden="true">
      {#each [0, 150, 300] as delay (delay)}
        <span
          class="size-1 animate-pulse rounded-full bg-gray-300"
          style:animation-delay="{delay}ms"
        ></span>
      {/each}
    </span>
    <span class="rounded-sm bg-raised px-1.5">{text}</span>
  {/if}
</p>
