<script module lang="ts">
  import { Room } from "../../lib/files";

  /** For the lines and marks of all texts on the page. A long message full of code has 1000. */
  const room = new Room(10_000);
  /** Texts with fewer always have theirs. */
  const FEW = 20;
</script>

<script lang="ts">
  import { highlight, type Kind } from "../../lib/highlight";
  import { asTyped, isJumbo, parse } from "../../lib/markdown";
  import { copy } from "../../lib/menus";
  import { partsOf } from "../../lib/parts";
  import IconButton from "../ui/IconButton.svelte";
  import Inlines from "./Inlines.svelte";
  import InviteCard from "./InviteCard.svelte";

  type Props = {
    text: string;
    /** Where it is, if it's a message. */
    server?: string;
  };
  let { text, server = "" }: Props = $props();
  const place = { inView: true, load() {}, unload() {} };
  const blocks = $derived.by(() => {
    const blocks = parse(text);
    const parts = partsOf(blocks);
    return room.take(place, parts > FEW ? parts : 0) ? blocks : asTyped(text);
  });
  $effect(() => () => room.leave(place));
  const jumbo = $derived(isJumbo(blocks));

  const colours: Record<Kind, string> = {
    comment: "text-gray-400 italic",
    string: "text-emerald-300",
    number: "text-amber-300",
    keyword: "text-violet-300",
    name: "text-sky-300",
  };
</script>

{#each blocks as block, i (i)}
  {#if block.type === "paragraph"}
    <p class={jumbo ? "text-[2.4rem] leading-tight" : ""}>
      {#each block.lines as line, n (n)}{#if n}<br />{/if}<Inlines nodes={line} {jumbo} />{/each}
    </p>
  {:else if block.type === "plain"}
    <!-- As it's always as high, the page can leave it out while it's not in view. -->
    <p
      class="scroll-thin my-1 h-60 max-w-3xl overflow-y-auto rounded-md border border-line bg-black/25 p-2.5 whitespace-pre-wrap [content-visibility:auto]"
    >
      {block.text}
    </p>
  {:else if block.type === "invite"}
    {#key block.link}<InviteCard link={block.link} {server} />{/key}
  {:else if block.type === "heading"}
    <p class="mt-1 text-[1.1rem] font-bold"><Inlines nodes={block.children} /></p>
  {:else if block.type === "quote"}
    <blockquote class="my-0.5 border-l-2 border-gray-500 pl-2.5 text-gray-300">
      {#each block.lines as line, n (n)}{#if n}<br />{/if}<Inlines nodes={line} />{/each}
    </blockquote>
  {:else if block.type === "list"}
    <svelte:element
      this={block.ordered ? "ol" : "ul"}
      start={block.ordered ? block.start : undefined}
      class="my-0.5 pl-5 {block.ordered ? 'list-decimal' : 'list-disc'} marker:text-gray-400"
    >
      {#each block.items as item, n (n)}<li><Inlines nodes={item} /></li>{/each}
    </svelte:element>
  {:else}
    <div class="group/code relative my-1 max-w-3xl rounded-md border border-line bg-black/25">
      <pre
        class="scroll-thin overflow-x-auto p-2.5 pr-10 font-mono text-[0.82rem] leading-relaxed"><code
          >{#each highlight(block.text, block.language) as { text, kind }, n (n)}{#if kind}<span
                class={colours[kind]}>{text}</span
              >{:else}{text}{/if}{/each}</code
        ></pre>
      <span class="absolute top-1 right-1 flex items-center gap-1 text-[0.72rem] text-gray-400">
        {block.language}
        <IconButton
          icon="copy"
          label="Copy code"
          size="sm"
          class="opacity-0 group-hover/code:opacity-100 focus-visible:opacity-100"
          onclick={() => copy("code", block.text)}
        />
      </span>
    </div>
  {/if}
{/each}
