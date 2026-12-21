<script lang="ts">
  import { app, mentionsOf, type Tab } from "../../lib/app.svelte";
  import type { IconName } from "../../lib/icons";
  import { tip } from "../../lib/overlay.svelte";
  import { unreadOf } from "../../lib/lists";
  import { isMac } from "../../lib/platform";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import PeopleList from "./PeopleList.svelte";
  import SearchResults from "./SearchResults.svelte";
  import ServerList from "./ServerList.svelte";
  import SettingsList from "./SettingsList.svelte";
  import SlimList from "./SlimList.svelte";
  import UpdateButton from "./UpdateButton.svelte";

  let { slim = false }: { slim?: boolean } = $props();

  const tabs: { id: Tab; icon: IconName; label: string }[] = [
    { id: "people", icon: "users", label: "People" },
    { id: "servers", icon: "server", label: "Servers" },
    { id: "settings", icon: "settings", label: "Settings" },
  ];

  let body: HTMLElement;
  let joining = $state(false);
  let joinError = $state("");

  /** An invite in the search field, with or without "add:" before it. */
  const invite = $derived(/^\s*(?:add:\s*(.*)|(sept:.*))$/is.exec(app.query)?.slice(1));
  const link = $derived((invite?.[0] ?? invite?.[1] ?? "").trim());

  async function join() {
    if (!link || joining) return;
    joining = true;
    joinError = "";
    try {
      const id = await backend.joinServer(link);
      app.query = "";
      app.openServer(id);
    } catch (err) {
      joinError = reason(err);
    } finally {
      joining = false;
    }
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (invite) void join();
    else if (app.query.trim()) {
      body.querySelector<HTMLElement>("li [data-row]")?.click();
    }
  }

  /** Arrow keys walk from the search field through the rows. */
  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step || e.altKey || e.metaKey || e.ctrlKey) return;
    const stops = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-row]")];
    const at = stops.indexOf(document.activeElement as HTMLElement);
    if (at === -1) return;
    e.preventDefault();
    stops[Math.min(Math.max(at + step, 0), stops.length - 1)].focus();
  }

  function onescape(e: KeyboardEvent & { currentTarget: HTMLInputElement }) {
    if (e.key !== "Escape") return;
    if (app.query) e.preventDefault();
    else e.currentTarget.blur();
    app.query = "";
  }

  const listing = $derived(
    !slim && app.query.trim()
      ? "Search results"
      : slim && app.tab === "settings"
        ? "Servers"
        : tabs.find((t) => t.id === app.tab)?.label,
  );
  const mentioned = $derived(app.servers.some((s) => mentionsOf(s)));
  const written = $derived(app.chats.some((c) => c.request || unreadOf(c)));
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="flex h-full flex-col" {onkeydown}>
  <!-- The window buttons of a Mac reach down to 40px. -->
  <div class="drag relative shrink-0 {isMac ? 'h-8.5' : 'h-5'}">
    {#if isMac && !slim}
      <!-- Beside the window buttons, which end 65px in and are centred 19px down. Dark,
           with a faint light edge below, so it looks pressed into the sidebar. -->
      <span
        aria-hidden="true"
        class="pointer-events-none absolute top-0 left-19 flex h-9.5 items-center font-mono text-[0.8125rem] leading-none font-bold tracking-[-0.02em] text-black/50 [text-shadow:0_1px_0_rgb(255_255_255/0.09)] select-none"
      >
        // sept
      </span>
    {/if}
  </div>

  <div
    class="drag ml-2 flex shrink-0 items-center justify-center {slim
      ? 'flex-col'
      : 'mt-1 gap-1 rounded-lg bg-black/16 p-1 shadow-[inset_0_1px_2px_rgb(0_0_0/0.25)]'}"
    data-tip-side={slim ? "right" : undefined}
  >
    {#each tabs as { id, icon, label } (id)}
      {#if !slim || id !== "settings"}
        {const on = $derived(app.tab === id)}
        <button
          type="button"
          aria-label={label}
          aria-pressed={on}
          class="no-drag relative flex w-full items-center justify-center rounded-md transition-opacity short:h-9 {slim
            ? 'h-12'
            : 'h-10'} {on ? 'bg-white/12 shadow-[var(--edge)]' : 'opacity-65 hover:opacity-100'}"
          {@attach tip(label)}
          onclick={() => app.showTab(id)}
        >
          <Icon name={icon} size="1.5em" />
          {#if ((id === "servers" && mentioned) || (id === "people" && written)) && !on}
            <span class="absolute top-2.5 left-[calc(50%+0.6rem)] size-1.5 rounded-full bg-bad"
            ></span>
          {/if}
        </button>
      {/if}
    {/each}
    {#if slim}
      <button
        type="button"
        aria-label="Search"
        class="no-drag flex h-12 w-full items-center justify-center rounded-md opacity-65 transition-opacity hover:opacity-100 short:h-9"
        {@attach tip("Search and settings", "mod+k")}
        onclick={() => app.search()}
      >
        <Icon name="search" size="1.5em" />
      </button>
    {/if}
  </div>

  {#if !slim}
    <form class="field relative mt-1.5 mb-2 ml-2 flex h-8 shrink-0 items-center" onsubmit={submit}>
      <Icon name="search" class="absolute left-2 text-gray-400" />
      <input
        data-row
        class="h-full w-full min-w-0 bg-transparent pr-7 pl-8 text-[0.9rem]"
        placeholder="Search"
        aria-label="Search"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        bind:value={app.query}
        oninput={() => (joinError = "")}
        onkeydown={onescape}
        {@attach (input) => {
          if (!app.wantsSearch) return;
          app.wantsSearch = false;
          input.focus();
          input.select();
        }}
      />
      {#if app.query}
        <IconButton
          icon="x"
          label="Clear search"
          size="xs"
          class="absolute right-1.5"
          onclick={() => (app.query = "")}
        />
      {/if}
    </form>
  {/if}

  <nav
    bind:this={body}
    class="scroll-hidden min-h-0 flex-1 overflow-y-auto"
    aria-label={listing}
    data-tip-side={slim ? "right" : undefined}
  >
    {#if slim}
      <SlimList people={app.tab === "people"} />
    {:else if invite}
      <p class="ml-3">Join a server</p>
      {#if joinError}
        <p class="mt-1 ml-4 text-sm text-bad" role="alert">{joinError}</p>
      {:else}
        <p class="mt-1 ml-4 text-sm text-gray-400" role="status">
          {joining ? "Joining" : link ? "Enter to join" : "Paste an invite"}
        </p>
      {/if}
    {:else if app.query.trim()}
      <SearchResults />
    {:else if app.tab === "people"}
      <PeopleList />
    {:else if app.tab === "servers"}
      <ServerList />
    {:else}
      <SettingsList />
    {/if}
  </nav>

  <UpdateButton {slim} />
</div>
