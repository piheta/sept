<script lang="ts">
  import { fade } from "svelte/transition";
  import { app } from "./lib/app.svelte";
  import { hasFiles } from "./lib/files";
  import { onshortcut, press } from "./lib/shortcuts";
  import { backend, call } from "./lib/services";
  import { isMac } from "./lib/platform";
  import { MS, sidebar } from "./lib/sidebar.svelte";
  import { EASE, split } from "./lib/split.svelte";
  import { updates } from "./lib/updates.svelte";
  import CallPill from "./components/call/CallPill.svelte";
  import Carried from "./components/Carried.svelte";
  import Dialogs from "./components/dialogs/Dialogs.svelte";
  import Panes from "./components/Panes.svelte";
  import SettingsPage from "./components/settings/SettingsPage.svelte";
  import Edge from "./components/sidebar/Edge.svelte";
  import Sidebar from "./components/sidebar/Sidebar.svelte";
  import Button from "./components/ui/Button.svelte";
  import ContextMenu from "./components/ui/ContextMenu.svelte";
  import Icon from "./components/ui/Icon.svelte";
  import TitleBar from "./components/ui/TitleBar.svelte";
  import Toasts from "./components/ui/Toasts.svelte";
  import Tooltip from "./components/ui/Tooltip.svelte";
  import Setup from "./components/setup/Setup.svelte";

  let pillWidth = $state(0);

  const loaded = $derived(!!app.snapshot);
  $effect(() => {
    void app.start();
  });
  $effect(() => {
    if (loaded) void updates.start();
  });
  backend.on("keys", press);

  // Once there is room for it again, it doesn't lie over the chat. And what is dragged out of it
  // goes where it lies.
  $effect(() => {
    if (!sidebar.hidden || split.drag) sidebar.close();
  });

  // A Mac's window has its buttons on the sidebar. Without that, they would be on the chat.
  const covered = $derived(!!app.me && !app.me.removed && !sidebar.shown);
  $effect(() => {
    if (isMac) void backend.showButtons(!covered);
  });

  /** Whether someone new is here. The app then appears around the picture they set up. */
  let fresh = false;
  $effect.pre(() => {
    if (app.snapshot && !app.me) fresh = !matchMedia("(prefers-reduced-motion: reduce)").matches;
  });
  const arrive = (node: Element) =>
    fade(node, fresh ? { delay: 450, duration: 500 } : { duration: 0 });

  function onkeydown(e: KeyboardEvent) {
    onshortcut(e);
    if (e.key !== "Escape" || e.defaultPrevented || app.dialog || !sidebar.over) return;
    e.preventDefault();
    sidebar.close();
  }
</script>

<!-- A web view would open files that are dropped on it, in place of the app. -->
<svelte:window
  bind:innerWidth={sidebar.room}
  {onkeydown}
  onfocus={() => app.seen()}
  ondragover={(e) => hasFiles(e.dataTransfer) && e.preventDefault()}
  ondrop={(e) => hasFiles(e.dataTransfer) && e.preventDefault()}
/>

{#if app.loadError}
  <main
    class="m-auto flex h-full max-w-sm flex-col items-center justify-center gap-3 p-4 text-center"
  >
    <Icon name="alert" size="1.8rem" class="text-bad" />
    <h1 class="text-[1.15rem] font-semibold">Sept couldn't start</h1>
    <p class="selectable text-gray-300">{app.loadError}</p>
    <Button look="main" onclick={() => app.reload()}>Try again</Button>
  </main>
{:else if app.snapshot && !app.me}
  <Setup />
{:else if app.me?.removed}
  <div class="drag absolute inset-x-0 top-0 h-10 short:h-7"></div>
  <main
    class="m-auto flex h-full max-w-sm flex-col items-center justify-center gap-3 p-4 text-center"
  >
    <Icon name="monitor" size="1.8rem" class="text-gray-400" />
    <h1 class="text-[1.15rem] font-semibold">This device was removed</h1>
    <p class="text-gray-300">
      You removed it on another device. What it has stays here until you delete it.
    </p>
    <Button look="danger" onclick={() => (app.dialog = { kind: "erase" })}>
      Delete everything
    </Button>
  </main>
{:else if app.snapshot}
  <!-- Above everything, but ends where the buttons begin. See main.go for the Mac. -->
  <div class="drag absolute inset-x-0 top-0 z-10 h-4.5 short:h-3"></div>
  <div class="flex h-full" in:arrive>
    {#if sidebar.over}
      <button
        type="button"
        class="fixed inset-0 z-20 animate-appear cursor-default bg-black/30"
        aria-label="Close sidebar"
        tabindex="-1"
        onclick={() => sidebar.close()}
      ></button>
    {/if}
    <!-- The room that the sidebar takes from the chat. -->
    <div
      class="shrink-0"
      style:width="{sidebar.hidden ? 0 : sidebar.width}px"
      style:transition={sidebar.sliding ? `width ${MS}ms ${EASE}` : "none"}
    ></div>
    <aside
      aria-label="Sidebar"
      class="fixed top-(--bar) bottom-0 left-0 pr-2 {sidebar.floats
        ? 'drawer z-20'
        : ''} {sidebar.shown ? '' : 'invisible -translate-x-full'}"
      style:width="calc({sidebar.width}px + 0.5rem)"
      style:transition="translate {MS}ms {EASE}, visibility 0s {sidebar.shown
        ? 0
        : MS}ms{sidebar.floats ? '' : ', background-color 150ms, box-shadow 150ms'}"
      inert={!sidebar.shown}
    >
      <Sidebar />
    </aside>
    <Edge />

    <!-- The header in the top right leaves room for the call's pill. -->
    <main
      class="@container relative mt-(--lead) mr-2 mb-2 flex min-w-0 flex-1 flex-col {sidebar.shown
        ? ''
        : 'nub'}"
      style:--pill={call.status !== "idle" ? `${pillWidth + 8}px` : undefined}
    >
      {#if app.tab === "settings"}
        <SettingsPage />
      {:else}
        <Panes />
      {/if}
      <CallPill bind:width={pillWidth} />
    </main>
  </div>
{:else}
  <p
    class="flex h-full animate-appear items-center justify-center text-gray-300 [animation-delay:1s] [animation-fill-mode:backwards]"
    role="status"
  >
    Starting
  </p>
{/if}

<TitleBar />
<Dialogs />
<ContextMenu />
<Toasts />
<Tooltip />
<Carried />
