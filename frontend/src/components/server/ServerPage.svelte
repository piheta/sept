<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { plain } from "../../lib/markdown";
  import { personMenu, pin, serverMenu } from "../../lib/menus";
  import { openMenu, tip } from "../../lib/overlay.svelte";
  import { usePane } from "../../lib/pane";
  import { colourOf, groupsOf } from "../../lib/roles";
  import { monthOf } from "../../lib/time";
  import type { IconName } from "../../lib/icons";
  import type { Server } from "../../lib/types";
  import CallError from "../call/CallError.svelte";
  import Markdown from "../chat/Markdown.svelte";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Landscape from "../ui/Landscape.svelte";
  import ProfilePicture from "../ui/ProfilePicture.svelte";
  import ServerIcon from "../ui/ServerIcon.svelte";
  import PlanCard from "./PlanCard.svelte";

  let { server }: { server: Server } = $props();
  const pane = usePane();

  const owner = $derived(server.members.find((m) => m.owner));
  const facts: { icon: IconName; text: string }[] = $derived([
    ...(owner ? [{ icon: "crown" as const, text: app.nameOf(owner.key, server) }] : []),
    ...(server.since ? [{ icon: "clock" as const, text: `Since ${monthOf(server.since)}` }] : []),
    { icon: "server", text: server.node.replace(/:7378$/, "") },
  ]);

  /** Today becomes yesterday while the page is open. */
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 60_000);
    return () => clearInterval(timer);
  });
</script>

{#snippet none(icon: IconName, label: string)}
  <div
    role="img"
    aria-label={label}
    class="flex h-20 items-center justify-center rounded-lg border border-dashed border-line text-gray-500"
    {@attach tip(label)}
  >
    <Icon name={icon} size="1.75rem" class="opacity-60 [stroke-width:1.5]" />
  </div>
{/snippet}

<div
  class="surface @container flex min-h-0 flex-1 flex-col scroll-hidden overflow-y-auto overscroll-none"
>
  <header
    class="drag relative isolate flex min-h-44 text-shadow-sm shrink-0 flex-col p-4 pt-3 short:min-h-0"
  >
    <div class="absolute inset-0 -z-10 bg-gray-900">
      {#if server.background}
        <ProfilePicture id={server.background} />
      {:else}
        <Landscape id={server.id} class="opacity-60" />
      {/if}
      <div class="absolute inset-0 bg-linear-to-b from-black/40 to-black/70"></div>
    </div>
    <!-- Beside the call's pill, or below it if there's no room. -->
    <div class="flow-root">
      {#if app.shown.at(-1) === pane}<div class="float-right h-9 w-(--pill)"></div>{/if}
      <div class="float-right flex gap-1.5">
        <Button
          icon="user-plus"
          look="glass"
          class="@max-sm:px-2"
          onclick={() => (app.dialog = { kind: "invite", server: server.id })}
        >
          <span class="@max-sm:sr-only">Invite</span>
        </Button>
        {#if app.can(server, "page")}
          <Button
            icon="pencil"
            look="glass"
            class="@max-sm:px-2"
            onclick={() => (app.dialog = { kind: "edit-server", server: server.id })}
          >
            <span class="@max-sm:sr-only">Edit</span>
          </Button>
        {/if}
        <IconButton
          icon="more"
          label="{server.name} options"
          aria-haspopup="menu"
          onclick={(e) => serverMenu(e, server, true)}
        />
      </div>
    </div>
    <div class="mt-auto flex gap-4 pt-3 @max-sm:gap-3">
      <ServerIcon {server} size="min(4.5rem, 18vh)" />
      <div class="min-w-0 flex-1 self-center">
        <h1 class="text-[1.4rem] leading-tight font-bold [overflow-wrap:anywhere]">
          {server.name}
        </h1>
        {#if server.about}
          <div
            class="no-drag scroll-thin max-h-40 overflow-y-auto text-[0.92rem] [overflow-wrap:anywhere] text-gray-200"
          >
            <Markdown text={server.about} />
          </div>
        {/if}
        <ul class="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-[0.85rem] text-gray-300">
          {#each facts as { icon, text } (icon)}
            <li class="flex min-w-0 items-center gap-1.5">
              <Icon name={icon} /><span class="truncate">{text}</span>
            </li>
          {/each}
        </ul>
      </div>
    </div>
  </header>
  <CallError />

  <div class="flex flex-1 flex-col @md:flex-row">
    <div class="min-w-0 flex-1 space-y-6 p-4">
      <section>
        <div class="mb-1.5 flex items-center justify-between">
          <h2 class="font-semibold">Plans</h2>
          <Button
            small
            class="-mr-2.5 text-gray-400"
            onclick={() => (app.dialog = { kind: "plan", server: server.id })}
          >
            New plan
          </Button>
        </div>
        <ul class="space-y-2">
          {#each server.plans as plan (plan.id)}
            <PlanCard {server} {plan} {now} />
          {:else}
            <li>{@render none("calendar", "No plans yet")}</li>
          {/each}
        </ul>
      </section>
      <section>
        <h2 class="mb-2 font-semibold">Pinned</h2>
        {#if server.pinned.length}
          <ul class="card divide-y divide-line overflow-hidden bg-panel">
            {#each server.pinned as message (message.id)}
              <li>
                <button
                  type="button"
                  class="flex w-full gap-2.5 p-3 text-left hover:bg-hover focus-visible:outline-offset-[-2px]"
                  onclick={() => app.jump(server.id, message)}
                  oncontextmenu={(e) => openMenu(e, "Pinned message", [pin(server, message)])}
                >
                  <Avatar id={message.key} size="1.75rem" />
                  <span class="min-w-0 flex-1 text-[0.9rem]">
                    <span class="block truncate text-[0.88rem] text-gray-400">
                      <span class="font-semibold text-white">{message.name}</span>
                      in {server.channels.find((c) => c.id === message.channel)?.name}
                    </span>
                    <span class="line-clamp-3 [overflow-wrap:anywhere] text-gray-200">
                      {plain(message.text) || message.files.map((f) => f.name).join(", ")}
                    </span>
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {:else}
          {@render none("pin", "Nothing pinned yet")}
        {/if}
      </section>
    </div>
    <div class="border-line p-2 @md:w-44 @md:border-l @xl:w-52">
      {#each groupsOf(server) as { title, colour, members }}
        <h2 class="mt-2 mb-1 flex gap-1 px-2 text-[0.85rem] text-gray-400" style:color={colour}>
          <span class="truncate">{title}</span>
          <span class="tabular-nums">{members.length}</span>
        </h2>
        <ul class="mb-3 grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))]">
          {#each members as { key, online, owner } (key)}
            {const menu = (e: MouseEvent) => personMenu(e, key, server, pane)}
            <li>
              <button
                type="button"
                aria-haspopup="menu"
                class="flex h-8 w-full items-center rounded-md px-2 text-left text-[0.92rem] hover:bg-hover"
                onclick={menu}
                oncontextmenu={menu}
              >
                <span class="flex min-w-0 items-center {online ? '' : 'opacity-50'}">
                  <Avatar id={key} size="1.375rem" class="mr-2" />
                  <span class="truncate" style:color={colourOf(server, key)}>
                    {app.nameOf(key, server)}
                  </span>
                  {#if owner}
                    <Icon name="crown" class="ml-1.5 text-gray-400" />
                    <span class="sr-only">Owner</span>
                  {/if}
                </span>
              </button>
            </li>
          {/each}
        </ul>
      {/each}
    </div>
  </div>
</div>
