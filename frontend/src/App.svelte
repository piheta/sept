<script lang="ts">
  import { app } from "./lib/app.svelte";
  import { hasFiles } from "./lib/files";
  import { onshortcut } from "./lib/shortcuts";
  import { load, save } from "./lib/storage";
  import { updates } from "./lib/updates.svelte";
  import CallStage from "./components/call/CallStage.svelte";
  import ChatView from "./components/chat/ChatView.svelte";
  import Dialogs from "./components/dialogs/Dialogs.svelte";
  import NoServers from "./components/NoServers.svelte";
  import SettingsPage from "./components/settings/SettingsPage.svelte";
  import Resizer from "./components/sidebar/Resizer.svelte";
  import Sidebar from "./components/sidebar/Sidebar.svelte";
  import Button from "./components/ui/Button.svelte";
  import ContextMenu from "./components/ui/ContextMenu.svelte";
  import Icon from "./components/ui/Icon.svelte";
  import Toasts from "./components/ui/Toasts.svelte";
  import Tooltip from "./components/ui/Tooltip.svelte";
  import Welcome from "./components/Welcome.svelte";

  const MIN = 180;
  const SLIM = 70;
  const SNAP = 110;

  let windowWidth = $state(innerWidth);
  let width = $state(load("sidebar-width", MIN));
  let collapsed = $state(load("sidebar-slim", false));

  const tiny = $derived(windowWidth <= 450);
  const slim = $derived(collapsed || tiny);
  const shownWidth = $derived(slim ? SLIM : Math.min(width, windowWidth / 2));

  $effect(() => {
    void app.start();
    void updates.start();
  });

  // Search needs the full sidebar, so a narrow one opens over the chat.
  $effect(() => {
    if (!slim) app.drawer = false;
    else if (app.wantsSearch) app.drawer = true;
  });

  function resize(next: number, done: boolean) {
    collapsed = next < SNAP;
    if (!collapsed) width = Math.round(Math.min(Math.max(next, MIN), windowWidth / 2));
    if (done) {
      save("sidebar-slim", collapsed);
      save("sidebar-width", width);
    }
  }

  function onkeydown(e: KeyboardEvent) {
    onshortcut(e);
    if (e.key === "Escape" && !e.defaultPrevented && !app.dialog) app.drawer = false;
  }
</script>

<!-- A web view would open files that are dropped on it, in place of the app. -->
<svelte:window
  bind:innerWidth={windowWidth}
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
  <Welcome />
{:else if app.snapshot}
  <!-- Above everything, but ends where the buttons begin. See main.go for the Mac. -->
  <div class="drag absolute inset-x-0 top-0 z-10 h-4.5 short:h-3"></div>
  <div class="flex h-full">
    {#if slim && app.drawer}
      <button
        type="button"
        class="fixed inset-0 z-20 cursor-default bg-black/30"
        aria-label="Close sidebar"
        tabindex="-1"
        onclick={() => (app.drawer = false)}
      ></button>
      <aside
        aria-label="Sidebar"
        class="fixed inset-y-0 left-0 z-20 w-60 animate-appear bg-[rgb(28_39_56)] pr-2 shadow-2xl"
      >
        <Sidebar />
      </aside>
    {/if}
    <aside
      aria-label="Sidebar"
      class="relative h-full shrink-0"
      style:width="{shownWidth}px"
      inert={slim && app.drawer}
    >
      <Sidebar {slim} />
    </aside>
    <Resizer {slim} width={shownWidth} disabled={tiny} onresize={resize} />

    <main class="relative mt-2.5 mr-2 mb-2 flex min-w-0 flex-1 flex-col">
      {#if app.tab === "settings"}
        <SettingsPage />
      {:else if app.server && app.channel}
        {#if app.chat}
          {#key app.chat}
            <ChatView chat={app.chat} server={app.server} channel={app.channel} />
          {/key}
        {:else}
          <CallStage server={app.server} channel={app.channel} />
        {/if}
      {:else}
        <div class="flex flex-1 rounded-md bg-panel">
          {#if app.server}
            <p class="m-auto p-4 text-gray-300">This server has no channels yet.</p>
          {:else}
            <NoServers />
          {/if}
        </div>
      {/if}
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

<Dialogs />
<ContextMenu />
<Toasts />
<Tooltip />
