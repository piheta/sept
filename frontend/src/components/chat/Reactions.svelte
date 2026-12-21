<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { usePane } from "../../lib/pane";
  import { describe } from "../../lib/emotes";
  import { tip } from "../../lib/overlay.svelte";
  import type { Reaction } from "../../lib/types";
  import Emote from "../ui/Emote.svelte";

  let {
    reactions,
    onreact,
  }: { reactions: Reaction[]; onreact: (emote: string, on: boolean) => void } = $props();
  const pane = usePane();

  function who(reaction: Reaction): string {
    const names = reaction.keys.map((k) =>
      k === app.me?.key ? "You" : app.nameOf(k, pane.server),
    );
    const shown = names.length > 4 ? [...names.slice(0, 3), `${names.length - 3} others`] : names;
    return `${new Intl.ListFormat().format(shown)}: ${describe(reaction.emote).name}`;
  }
</script>

<ul class="mt-1 mb-0.5 flex flex-wrap gap-1">
  {#each reactions as reaction (reaction.emote)}
    {const mine = $derived(reaction.keys.includes(app.me?.key ?? ""))}
    <li>
      <button
        type="button"
        aria-pressed={mine}
        aria-label="{describe(reaction.emote).name}, {reaction.keys.length}"
        class="flex h-6 items-center gap-1 rounded-md border px-1.5 text-[0.8rem] tabular-nums transition-colors {mine
          ? 'border-sky-300/40 bg-sky-400/15 text-sky-100'
          : 'border-transparent bg-white/6 text-gray-300 hover:border-white/15'}"
        {@attach tip(who(reaction))}
        onclick={() => onreact(reaction.emote, !mine)}
      >
        <Emote value={reaction.emote} />
        {reaction.keys.length}
      </button>
    </li>
  {/each}
</ul>
