<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import type { Server } from "../../lib/types";
  import Button from "../ui/Button.svelte";

  let { chat, name }: { chat: Server; name: string } = $props();

  /** Where they know each other from. */
  const shared = $derived(
    app.servers.filter((s) => s.members.some((m) => m.key === chat.peer)).map((s) => s.name),
  );
</script>

<div
  class="card mb-2 flex flex-wrap items-center gap-x-3 gap-y-2 bg-panel px-3 py-2"
  role="region"
  aria-label={chat.request ? "Message request" : "Another node"}
>
  <p class="min-w-52 flex-1 text-[0.9rem] break-words text-gray-300">
    <strong class="font-medium text-gray-100">{name}</strong>
    {#if !chat.request}
      has this chat on {chat.asks}, a node you don't use. You don't get each other's messages until
      you use it too. It sees your IP address then.
    {:else}
      wants to talk to you{shared.length ? `. You're both in ${shared.join(", ")}` : ""}.
      {#if chat.asks}
        The chat is on {chat.asks}, a node you don't use. It sees your IP address once you accept or
        answer.
      {:else}
        Answering accepts too.
      {/if}
    {/if}
  </p>
  <div class="flex shrink-0 gap-2">
    {#if chat.request}
      <Button onclick={() => app.declineChat(chat.id)}>Decline</Button>
    {/if}
    <Button look="main" onclick={() => app.acceptChat(chat.id)}>
      {chat.request ? "Accept" : "Use this node"}
    </Button>
  </div>
</div>
