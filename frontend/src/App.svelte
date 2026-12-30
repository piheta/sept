<script lang="ts">
  import { fade } from "svelte/transition";
  import { app } from "./lib/app.svelte";
  import { hasFiles } from "./lib/files";
  import { onshortcut } from "./lib/shortcuts";
  import { call } from "./lib/services";
  import { isWindows } from "./lib/platform";
  import { load, save } from "./lib/storage";
  import { updates } from "./lib/updates.svelte";
  import CallPill from "./components/call/CallPill.svelte";
  import Carried from "./components/Carried.svelte";
  import Dialogs from "./components/dialogs/Dialogs.svelte";
  import Panes from "./components/Panes.svelte";
  import SettingsPage from "./components/settings/SettingsPage.svelte";
  import Resizer from "./components/sidebar/Resizer.svelte";
  import Sidebar from "./components/sidebar/Sidebar.svelte";
  import Button from "./components/ui/Button.svelte";
  import ContextMenu from "./components/ui/ContextMenu.svelte";
  import Icon from "./components/ui/Icon.svelte";
  import TitleBar from "./components/ui/TitleBar.svelte";
  import Toasts from "./components/ui/Toasts.svelte";
  import Tooltip from "./components/ui/Tooltip.svelte";
  import Setup from "./components/setup/Setup.svelte";

  const MIN = 180;
  const SLIM = 70;
  const SNAP = 110;

  let windowWidth = $state(innerWidth);
  let width = $state(load("sidebar-width", MIN));
  let collapsed = $state(load("sidebar-slim", false));
  let pillWidth = $state(0);

  const tiny = $derived(windowWidth <= 450);
  const slim = $derived(collapsed || tiny);
  const shownWidth = $derived(slim ? SLIM : Math.min(width, windowWidth / 2));

  const loaded = $derived(!!app.snapshot);
  $effect(() => {
    void app.start();
  });
  $effect(() => {
    if (loaded) void updates.start();
  });

  // Search needs the full sidebar, so a narrow one opens over the chat.
  $effect(() => {
    if (!slim) app.drawer = false;
    else if (app.wantsSearch) app.drawer = true;
  });

  /** Whether someone new is here. The app then appears around the picture they set up. */
  let fresh = false;
  $effect.pre(() => {
    if (app.snapshot && !app.me) fresh = !matchMedia("(prefers-reduced-motion: reduce)").matches;
  });
  const arrive = (node: Element) =>
    fade(node, fresh ? { delay: 450, duration: 500 } : { duration: 0 });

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
        class="floating fixed top-(--bar) bottom-0 left-0 z-20 w-60 animate-appear pr-2"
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

    <!-- The header in the top right leaves room for the call's pill. -->
    <main
      class="@container relative mr-2 mb-2 flex min-w-0 flex-1 flex-col {isWindows ? '' : 'mt-2.5'}"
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
