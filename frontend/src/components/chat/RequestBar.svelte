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
  class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md bg-panel px-3 py-2"
  role="region"
  aria-label="Message request"
>
  <p class="min-w-0 flex-1 text-[0.9rem] text-gray-300">
    <strong class="font-medium text-gray-100">{name}</strong> wants to talk to you{shared.length
      ? `. You're both in ${shared.join(", ")}`
      : ""}. Answering accepts too.
  </p>
  <div class="flex shrink-0 gap-2">
    <Button onclick={() => app.declineChat(chat.id)}>Decline</Button>
    <Button look="main" onclick={() => app.acceptChat(chat.id)}>Accept</Button>
  </div>
</div>
