<script lang="ts">
  import { inFront } from "../../lib/app.svelte";
  import { tip } from "../../lib/overlay.svelte";
  import { updates } from "../../lib/updates.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";

  let { slim = false }: { slim?: boolean } = $props();

  // Sept updates while nobody looks. So the time only counts once someone is here, and not while
  // they are about to click.
  let here = $state(inFront());
  let over = $state(false);
  $effect(() => {
    if (!updates.isNew || !here || over) return;
    const timer = setTimeout(() => updates.seen(), 5000);
    return () => clearTimeout(timer);
  });

  const look = $derived(
    `mt-1 mb-2 ml-2 flex shrink-0 items-center gap-2 rounded-md bg-white/12 text-[0.9rem] shadow-[var(--edge)] transition-colors hover:bg-white/18 ${
      slim ? "mr-1.5 justify-center" : "px-2.5"
    }`,
  );
</script>

<svelte:window onfocus={() => (here = inFront())} />

{#if updates.label}
  <button
    type="button"
    aria-label={updates.label}
    class="h-8 {look}"
    {@attach slim && tip(updates.label)}
    onclick={() => updates.install()}
  >
    <Icon name={updates.status?.fixed ? "download" : "restart"} />
    {#if !slim}<span class="truncate">{updates.label}</span>{/if}
  </button>
{/if}
<div
  class="contents"
  role="status"
  onpointerenter={() => (over = true)}
  onpointerleave={() => (over = false)}
  onfocusin={() => (over = true)}
  onfocusout={() => (over = false)}
>
  {#if updates.isNew && !updates.label}
    {const title = $derived(`Updated to ${updates.status?.current}`)}
    <div class="relative flex shrink-0 animate-appear">
      <button
        type="button"
        aria-label="{title}. See what's new"
        class="min-w-0 flex-1 text-left leading-snug {slim ? 'h-8' : 'py-1.5 pr-8'} {look}"
        {@attach slim && tip(`${title}. See what's new`)}
        onclick={() => updates.readNews()}
      >
        {#if slim}
          <Icon name="check" class="text-ok" />
        {:else}
          <span class="min-w-0">
            <span class="block truncate">{title}</span>
            <span class="block truncate text-[0.8rem] text-accent">See what's new</span>
          </span>
        {/if}
      </button>
      {#if !slim}
        <IconButton
          icon="x"
          label="Dismiss"
          size="xs"
          class="absolute top-2.5 right-1.5"
          onclick={() => updates.seen()}
        />
      {/if}
    </div>
  {/if}
</div>
