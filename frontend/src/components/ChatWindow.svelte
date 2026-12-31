<script lang="ts">
  import { app, inFront } from "../lib/app.svelte";
  import { draftOf, holding, keepPassed } from "../lib/drafts.svelte";
  import { hasFiles } from "../lib/files";
  import { handle } from "../lib/own";
  import { backend } from "../lib/services";
  import { onshortcut } from "../lib/shortcuts";
  import type { Place } from "../lib/types";
  import Dialogs from "./dialogs/Dialogs.svelte";
  import PaneView from "./PaneView.svelte";
  import Button from "./ui/Button.svelte";
  import CloseWindow from "./ui/CloseWindow.svelte";
  import ContextMenu from "./ui/ContextMenu.svelte";
  import Icon from "./ui/Icon.svelte";
  import Toasts from "./ui/Toasts.svelte";
  import Tooltip from "./ui/Tooltip.svelte";

  /** All there is in the window of a chat: that chat, and what comes up over it. */
  let { own }: { own: Place } = $props();

  const pane = $derived(app.pane);
  const there = $derived(pane.channel && pane.chat);
  const title = $derived(pane.server && pane.channel && app.titleOf(pane.server, pane.channel));

  $effect(() => void app.start());
  $effect(() => {
    if (title) backend.nameWindow(title).catch(() => {});
  });

  // The main window takes over what is written here when this one closes.
  // svelte-ignore state_referenced_locally
  const draft = draftOf(own.server, own.channel);
  $effect(() => keepPassed(draft));
  const holds = $derived(holding(draft));
  $effect(() => void backend.holdChat(own, holds));

  // It also tells about new messages, unless someone looks at them here.
  let front = $state(inFront());
  const look = () => (front = inFront());
  $effect(() => void backend.chatInFront(own, front));

  const close = () => backend.closeChatWindow(own);
  // Another device removed this one. The main window says so, and nothing goes out from here
  // any more. So there is no question about what would be lost.
  $effect(() => {
    if (app.me?.removed) void backend.holdChat(own, false).then(close);
  });
</script>

<!-- A web view would open files that are dropped on it, in place of the chat. -->
<svelte:window
  onkeydown={onshortcut}
  onfocus={() => (look(), app.seen())}
  onblur={look}
  ondragover={(e) => hasFiles(e.dataTransfer) && e.preventDefault()}
  ondrop={(e) => hasFiles(e.dataTransfer) && e.preventDefault()}
/>
<svelte:document onvisibilitychange={look} />

<!-- Without a title bar, the edge above the chat moves the window, as the chat's header does. -->
{#if handle}<div class="drag fixed inset-x-0 top-0 h-2"></div>{/if}
<main class="@container flex h-full flex-col p-2">
  {#if app.snapshot && there}
    <div class="flex min-h-0 flex-1"><PaneView {pane} /></div>
  {:else}
    <div class="surface flex min-h-0 flex-1 flex-col">
      <div class="drag flex h-14 shrink-0 items-center justify-end pr-2 short:h-11">
        {#if handle}<CloseWindow />{/if}
      </div>
      <div class="flex min-h-0 flex-1 overflow-y-auto">
        <div class="m-auto flex max-w-sm min-w-0 flex-col items-center gap-3 p-4 text-center">
          {#if app.loadError}
            <Icon name="alert" size="1.8rem" class="text-bad" />
            <h1 class="text-[1.15rem] font-semibold">Couldn't open the chat</h1>
            <p class="selectable text-gray-300">{app.loadError}</p>
            <Button look="main" onclick={() => app.reload()}>Try again</Button>
          {:else if app.snapshot}
            <Icon name="message" size="1.8rem" class="text-gray-400" />
            <h1 class="text-[1.15rem] font-semibold">This chat isn't there any more</h1>
            <Button look="glass" onclick={close}>Close window</Button>
          {/if}
        </div>
      </div>
    </div>
  {/if}
</main>

<Dialogs />
<ContextMenu />
<Toasts />
<Tooltip />
