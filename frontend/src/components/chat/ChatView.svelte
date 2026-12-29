<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Chat } from "../../lib/chat.svelte";
  import { draftOf } from "../../lib/drafts.svelte";
  import { dropped, hasFiles } from "../../lib/files";
  import { leave } from "../../lib/menus";
  import { usePane } from "../../lib/pane";
  import { onlyThey } from "../../lib/roles";
  import type { Channel, Server } from "../../lib/types";
  import Header from "../Header.svelte";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import Composer from "./Composer.svelte";
  import MessageList from "./MessageList.svelte";
  import RequestBar from "./RequestBar.svelte";

  let { chat, server, channel }: { chat: Chat; server: Server; channel: Channel } = $props();

  // The parent remounts this per channel, so reading `chat` once is intended.
  // svelte-ignore state_referenced_locally
  const draft = draftOf(chat.server, chat.channel);
  /** Our notes to ourselves. */
  const notes = $derived(!!server.peer && server.peer === app.me?.key);
  /** A private chat is called after the other person. */
  const title = $derived(
    notes
      ? `${app.nameOf(server.peer, server)} (you)`
      : server.peer
        ? app.nameOf(server.peer, server)
        : channel.name,
  );
  const canWrite = $derived(!server.out && app.canWrite(server, channel));
  let editing = $state("");
  const pane = usePane();
  let panel: HTMLElement;

  let dropping = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;

  /** Files dropped anywhere go to the chat, or with two side by side, to the one below. */
  const mine = (e: DragEvent) =>
    canWrite &&
    (!app.split ||
      (e.target instanceof Node && !!panel.closest("[data-pane]")?.contains(e.target)));

  // Web views disagree on when a drag leaves the window, but all of them keep
  // sending dragover for as long as it is over it.
  function ondrag(e: DragEvent) {
    if (!hasFiles(e.dataTransfer)) return;
    dropping = mine(e);
    clearTimeout(timer);
    if (!dropping) return;
    timer = setTimeout(() => (dropping = false), 600);
    // Wails has just turned the files down, on this same event: its own drops are off,
    // as they only give Go the paths. The window hears of it last, so this counts.
    // Without it, the drop never comes.
    e.dataTransfer!.dropEffect = "copy";
  }

  function ondrop(e: DragEvent) {
    dropping = false;
    if (hasFiles(e.dataTransfer) && mine(e)) draft.attach(dropped(e.dataTransfer!));
  }

  function editLast() {
    const last = chat.messages.findLast((m) => m.key === app.me?.key);
    if (last) editing = last.id;
  }

  /** Tells the pane how much sits below the panel, as the composer grows and shrinks. */
  function measureBelow(node: HTMLElement) {
    const observer = new ResizeObserver(() => (pane.below = node.offsetHeight));
    observer.observe(node);
    return () => {
      observer.disconnect();
      pane.below = 0;
    };
  }

  function edit(id: string) {
    editing = id;
    if (!id) document.querySelector<HTMLElement>("[aria-label^='Message ']")?.focus();
  }
</script>

<svelte:window ondragenter={ondrag} ondragover={ondrag} {ondrop} />

<div bind:this={panel} class="surface relative flex min-h-0 flex-1 flex-col">
  <Header
    {title}
    {server}
    channel={server.peer ? undefined : channel}
    person={server.peer || undefined}
  />
  <MessageList
    {chat}
    name={title}
    empty={notes ? "Notes to yourself. Only you see them." : undefined}
    {editing}
    onreply={canWrite
      ? (m) => {
          editing = "";
          draft.reply = m;
        }
      : undefined}
    onedit={edit}
  />
  {#if dropping}
    <div
      class="pointer-events-none absolute inset-0 z-20 flex animate-appear flex-col items-center justify-center gap-2 rounded-panel border border-dashed border-white/30 bg-raised/90 backdrop-blur"
    >
      <Icon name="paperclip" size="1.6rem" />
      <p>Drop to add to {title}</p>
    </div>
  {/if}
</div>
<div class="shrink-0" {@attach measureBelow}>
  <div class="h-2"></div>
  {#if server.request || server.asks}<RequestBar chat={server} name={title} />{/if}
  {#if server.out}
    <div class="card flex flex-wrap items-center gap-x-3 gap-y-2 bg-panel px-3 py-2">
      <p class="min-w-52 flex-1 text-[0.9rem] break-words text-gray-300" role="status">
        You need a new invite to {server.name}. Ask someone in the server.
      </p>
      <Button look="glass" onclick={() => leave(server)}>Remove from sidebar</Button>
    </div>
  {:else if channel.write && !canWrite}
    <p class="card bg-panel px-3 py-2 text-[0.9rem] text-gray-300" role="status">
      {onlyThey(server, channel.write)}
    </p>
  {:else}
    <Composer {chat} {draft} name={notes ? "yourself" : title} oneditlast={editLast} />
  {/if}
</div>
