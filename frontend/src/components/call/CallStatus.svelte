<script lang="ts">
  import type { Snippet } from "svelte";
  import { judge, rate, type Level } from "../../lib/health";
  import { justClosed, tip } from "../../lib/overlay.svelte";
  import { call } from "../../lib/services";
  import Popover from "../ui/Popover.svelte";

  let { children }: { children: Snippet } = $props();

  let anchor = $state<Element | null>(null);
  const health = $derived(judge(call.stats));

  const tones: Record<Level, string> = { good: "text-ok", fair: "text-warn", poor: "text-bad" };
  const bars: Record<Level, number> = { good: 3, fair: 2, poor: 1 };
  const words: Record<Level, string> = { good: "Good", fair: "Okay", poor: "Poor" };
</script>

{#snippet signal(level: Level)}
  <span class="flex h-3 items-end gap-0.5 {tones[level]}" aria-hidden="true">
    {#each [40, 70, 100] as height, i (height)}
      <span
        class="w-[3px] rounded-full bg-current {i < bars[level] ? '' : 'opacity-25'}"
        style:height="{height}%"
      ></span>
    {/each}
  </span>
{/snippet}

<div class="flex h-7 shrink-0 items-center gap-2.5 px-1 text-[0.75rem] text-gray-400">
  {#if call.status === "connected"}
    <button
      type="button"
      class="-ml-1 flex size-6 items-center justify-center rounded-md hover:bg-lift"
      aria-haspopup="dialog"
      aria-label={health.title}
      {@attach tip(health.title)}
      onclick={(e) => !justClosed() && (anchor = e.currentTarget)}
    >
      {@render signal(health.level)}
    </button>
    <span class="sr-only" role="status">{health.title}</span>
  {:else}
    <span class="flex items-center gap-1.5 whitespace-nowrap" role="status">
      <span class="size-1.5 rounded-full bg-warn"></span>
      {call.status === "reconnecting" ? "Reconnecting" : "Connecting"}
    </span>
  {/if}
  <span class="ml-auto flex items-center gap-1">{@render children()}</span>
</div>

{#if anchor && call.status === "connected"}
  <Popover {anchor} side="top" label="Connection" onclose={() => (anchor = null)}>
    <div class="w-60 p-3 text-[0.84rem]">
      <p class="flex items-center gap-2 font-semibold">
        {@render signal(health.level)}
        {health.title}
      </p>
      {#if health.advice}<p class="mt-1 text-gray-300">{health.advice}</p>{/if}
      <dl class="mt-2.5 grid grid-cols-[1fr_auto_auto] items-center gap-x-3 gap-y-1.5">
        {@render row("Route", call.direct ? "Direct" : "Through the node")}
        {@render row("Delay", `${Math.round(call.stats.rtt)} ms`, health.delay)}
        {@render row("Lost on the way", `${call.stats.loss.toFixed(0)}%`, health.lost)}
        {@render row("You receive", rate(call.stats.down))}
        {@render row("You send", rate(call.stats.up))}
      </dl>
    </div>
  </Popover>
{/if}

{#snippet row(name: string, value: string, level?: Level)}
  <dt class="text-gray-400">{name}</dt>
  <dd class="text-right tabular-nums {level ? '' : 'col-span-2'}">{value}</dd>
  {#if level}<dd class="w-9 {tones[level]}">{words[level]}</dd>{/if}
{/snippet}
