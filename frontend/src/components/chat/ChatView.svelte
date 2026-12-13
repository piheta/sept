<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Chat } from "../../lib/chat.svelte";
  import { draftOf } from "../../lib/drafts.svelte";
  import { hasFiles } from "../../lib/files";
  import type { Channel, Server } from "../../lib/types";
  import MiniPlayer from "../call/MiniPlayer.svelte";
  import Header from "../Header.svelte";
  import Icon from "../ui/Icon.svelte";
  import Composer from "./Composer.svelte";
  import MessageList from "./MessageList.svelte";

  let { chat, server, channel }: { chat: Chat; server: Server; channel: Channel } = $props();

  // The parent remounts this per channel, so reading `chat` once is intended.
  // svelte-ignore state_referenced_locally
  const draft = draftOf(chat.server, chat.channel);
  let editing = $state("");

  let dropping = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;

  // Web views disagree on when a drag leaves the window, but all of them keep
  // sending this event for as long as it is over it.
  function ondragover(e: DragEvent) {
    if (!hasFiles(e.dataTransfer)) return;
    dropping = true;
    clearTimeout(timer);
    timer = setTimeout(() => (dropping = false), 600);
  }

  function ondrop(e: DragEvent) {
    dropping = false;
    if (hasFiles(e.dataTransfer)) draft.attach(e.dataTransfer!.files);
  }

  function editLast() {
    const last = chat.messages.findLast((m) => m.key === app.me?.key);
    if (last) editing = last.id;
  }

  function edit(id: string) {
    editing = id;
    if (!id) document.querySelector<HTMLElement>("[aria-label^='Message ']")?.focus();
  }
</script>

<svelte:window {ondragover} {ondrop} />

<div class="relative flex min-h-0 flex-1 flex-col rounded-md bg-panel">
  <Header title={channel.name} {server} {channel} />
  <MessageList
    {chat}
    name={channel.name}
    {editing}
    onreply={(m) => {
      editing = "";
      draft.reply = m;
    }}
    onedit={edit}
  />
  <MiniPlayer />
  {#if dropping}
    <div
      class="pointer-events-none absolute inset-0 z-20 flex animate-appear flex-col items-center justify-center gap-2 rounded-md border border-dashed border-white/30 bg-raised/90"
    >
      <Icon name="paperclip" size="1.6rem" />
      <p>Drop to add to {channel.name}</p>
    </div>
  {/if}
</div>
<div class="h-2 shrink-0"></div>
<Composer {chat} {draft} name={channel.name} oneditlast={editLast} />
