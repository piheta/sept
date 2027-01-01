<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { INVITE_TEXT, type Inline } from "../../lib/markdown";
  import { personMenu } from "../../lib/menus";
  import { usePane } from "../../lib/pane";
  import { openLink } from "../../lib/platform";
  import Self from "./Inlines.svelte";
  import Spoiler from "./Spoiler.svelte";

  let { nodes, jumbo = false }: { nodes: Inline[]; jumbo?: boolean } = $props();
  const pane = usePane();
</script>

{#each nodes as node, i (i)}{#if node.type === "text"}{node.text}{:else if node.type === "bold"}<strong
      class="font-extrabold"
    >
      <Self nodes={node.children} />
    </strong>{:else if node.type === "italic"}<em>
      <Self nodes={node.children} />
    </em>{:else if node.type === "underline"}<u class="underline-offset-2">
      <Self nodes={node.children} />
    </u>{:else if node.type === "strike"}<s class="text-gray-400">
      <Self nodes={node.children} />
    </s>{:else if node.type === "spoiler"}<Spoiler
      nodes={node.children}
    />{:else if node.type === "code"}<code
      class="rounded-sm bg-black/30 px-1 py-0.5 font-mono text-[0.85em]"
    >
      {node.text}
    </code>{:else if node.type === "link"}<a
      href={node.href}
      title={node.href}
      class="rounded-sm text-accent hover:underline"
      onclick={(e) => {
        e.preventDefault();
        void app.attempt("Couldn't open the link", () => openLink(node.href));
      }}
    >
      <Self nodes={node.children} />
    </a>{:else if node.type === "invite"}<span class="text-gray-400">
      {INVITE_TEXT}
    </span>{:else if node.type === "emote"}<img
      src={node.url}
      alt=":{node.name}:"
      title=":{node.name}:"
      class="inline-block align-middle {jumbo ? 'h-12' : 'h-6'}"
    />{:else if node.type === "mention"}{const mine = $derived(node.key === app.me?.key)}<button
      type="button"
      class="rounded-sm px-0.5 font-semibold {mine
        ? 'bg-warn/20 text-amber-200 hover:bg-warn/30'
        : 'bg-accent/15 text-accent hover:bg-accent/25'}"
      onclick={(e) => personMenu(e, node.key, pane.server, pane)}
    >
      @{pane.server?.members.find((m) => m.key === node.key)?.name ?? node.name}
    </button>{/if}{/each}
