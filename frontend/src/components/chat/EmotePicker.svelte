<script lang="ts">
  import { emojiGroups } from "../../lib/emoji";
  import {
    describe,
    emotes,
    findPicks,
    recentPicks,
    rememberPick,
    type Pick,
  } from "../../lib/emotes";
  import { autofocus } from "../../lib/focus";
  import type { Anchor } from "../../lib/overlay.svelte";
  import Emote from "../ui/Emote.svelte";
  import Icon from "../ui/Icon.svelte";
  import Popover from "../ui/Popover.svelte";

  type Props = { anchor: Anchor; onpick: (pick: Pick) => void; onclose: () => void };
  let { anchor, onpick, onclose }: Props = $props();

  const STEP = 24;

  let query = $state("");
  let hovered = $state<Pick | null>(null);

  /** How many picks are on the page. All of them at once would stop what moves in the chat for a moment. */
  let drawn = $state(STEP);

  const groups = $derived(
    query
      ? [{ name: "Results", items: findPicks(query, 120) }]
      : [
          { name: "Recent", items: recentPicks(16) },
          { name: "Emotes", items: [...emotes.keys()].map(describe) },
          ...emojiGroups.map((g) => ({
            name: g.name,
            items: g.items.map((e): Pick => ({ value: e.char, name: e.name })),
          })),
        ],
  );

  const shown = $derived.by(() => {
    let room = drawn;
    return groups.map(({ name, items }) => {
      const part = items.slice(0, Math.max(0, room));
      room -= part.length;
      return { name, items: part };
    });
  });

  /** Adds some in each frame until the end of the list is out of sight, and again when it comes near. */
  function more(end: HTMLElement) {
    if (drawn >= groups.reduce((n, g) => n + g.items.length, 0)) return;
    const near = new IntersectionObserver(([e]) => e.isIntersecting && (drawn += STEP), {
      root: end.parentElement,
      rootMargin: "150px",
    });
    near.observe(end);
    return () => near.disconnect();
  }

  function choose(pick: Pick) {
    rememberPick(pick.value);
    onpick(pick);
  }

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const step = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 8, ArrowUp: -8 }[e.key];
    if (!step) return;
    const buttons = [...e.currentTarget.querySelectorAll<HTMLElement>("button")];
    const at = buttons.indexOf(document.activeElement as HTMLElement);
    const inField = at === -1;
    if (inField && e.key !== "ArrowDown") return;
    e.preventDefault();
    buttons[inField ? 0 : Math.max(0, Math.min(at + step, buttons.length - 1))]?.focus();
  }
</script>

<Popover {anchor} side="top" align="start" label="Emotes and emoji" {onclose} class="w-80">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="flex h-80 max-h-[calc(100vh-1.5rem)] flex-col p-2" {onkeydown}>
    <label class="field flex h-8 shrink-0 items-center">
      <Icon name="search" class="ml-2 text-gray-400" />
      <input
        class="w-full min-w-0 bg-transparent px-2 text-[0.9rem]"
        placeholder="Search emotes and emoji"
        aria-label="Search emotes and emoji"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        bind:value={query}
        onkeydown={(e) => {
          if (e.key === "Enter" && query && groups[0].items[0]) choose(groups[0].items[0]);
        }}
        {@attach autofocus}
      />
    </label>
    <div class="scroll-hidden mt-1 min-h-0 flex-1 overflow-y-auto">
      {#each shown as group (group.name)}
        {#if group.items.length}
          <h3 class="sticky top-0 z-10 bg-raised py-1 pl-1 text-[0.78rem] text-gray-400">
            {group.name}
          </h3>
          <div class="grid grid-cols-8">
            {#each group.items as pick (pick.value)}
              <button
                type="button"
                aria-label={pick.name}
                class="flex aspect-square items-center justify-center overflow-hidden rounded-md outline-none hover:bg-white/10 focus-visible:bg-white/15"
                onpointerenter={() => (hovered = pick)}
                onfocus={() => (hovered = pick)}
                onclick={() => choose(pick)}
              >
                <Emote value={pick.value} size="1.5rem" />
              </button>
            {/each}
          </div>
        {/if}
      {/each}
      {#if query && !groups[0].items.length}
        <p class="pt-10 text-center text-[0.88rem] text-gray-400">No match for "{query}"</p>
      {/if}
      <div class="h-px" {@attach more}></div>
    </div>
    <p
      class="flex h-6 shrink-0 items-center gap-2 border-t border-line px-1 pt-1.5 text-[0.8rem] text-gray-400"
    >
      {#if hovered}<Emote value={hovered.value} size="1rem" />
        {hovered.url ? `:${hovered.name}:` : hovered.name}{/if}
    </p>
  </div>
</Popover>
