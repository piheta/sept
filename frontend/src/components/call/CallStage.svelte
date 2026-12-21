<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { fit } from "../../lib/grid";
  import { call } from "../../lib/services";
  import { load, save } from "../../lib/storage";
  import type { Channel, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Header from "../Header.svelte";
  import CallStatus from "./CallStatus.svelte";
  import PersonTile from "./PersonTile.svelte";
  import ScreenTile from "./ScreenTile.svelte";

  let { server, channel }: { server: Server; channel: Channel } = $props();

  const GAP = 8;
  const joined = $derived(
    call.status !== "idle" && call.server === server.id && call.channel === channel.id,
  );
  const people = $derived(server.calls.find((c) => c.channel === channel.id)?.participants ?? []);
  const screens = $derived(
    people.flatMap((p) =>
      p.shares.filter((s) => s.kind === "screen").map((s) => ({ id: s.id, owner: p.key })),
    ),
  );
  const shown = $derived(
    screens.filter((s) => call.watching.includes(s.id) || call.sharing.includes(s.id)),
  );
  const waiting = $derived(screens.filter((s) => !shown.includes(s)));

  const unwatched = $derived(waiting.map((s) => s.id));
  const watchAll = () => unwatched.forEach((id) => call.watch(id));

  let picked = $state("");
  let showPeople = $state(load("stage-people", true));
  let stage = $state<HTMLElement>();
  let width = $state(0);
  let height = $state(0);
  let fullscreen = $state(false);

  const focus = $derived(shown.find((s) => s.id === picked));
  /** Big tiles: the focused screen, else those on, else invitations to watch. */
  const main = $derived(focus ? [focus] : shown.length ? shown : waiting);
  const strip = $derived(main === waiting ? [] : screens.filter((s) => !main.includes(s)));
  const grid = $derived(
    screens.length
      ? fit(main.length, width, height, GAP, 16 / 9)
      : fit(people.length, width, height, GAP, 4 / 3),
  );
  /** How wide the first row of big tiles is, which the strip below lines up with. */
  const gridWidth = $derived(
    Math.min(width, grid.columns * grid.width + (grid.columns - 1) * GAP) || width,
  );

  function toggleFocus(id: string) {
    picked = picked === id ? "" : id;
  }

  async function toggleFill(id: string) {
    if (fullscreen) return leaveFullscreen();
    picked = id;
    // A webview can have the API switched off; then the stage fills the window.
    if (document.fullscreenEnabled) {
      await app.attempt("Couldn't go full screen", async () => stage?.requestFullscreen());
    } else {
      fullscreen = true;
    }
  }

  async function leaveFullscreen() {
    if (document.fullscreenElement) await document.exitFullscreen();
    fullscreen = false;
  }

  // The way out sits on a screen tile, so never stay without one.
  $effect(() => {
    if (fullscreen && (!joined || !shown.length)) void leaveFullscreen();
  });
</script>

<svelte:document onfullscreenchange={() => (fullscreen = document.fullscreenElement === stage)} />
<svelte:window
  onkeydown={(e) => e.key === "Escape" && !e.defaultPrevented && fullscreen && leaveFullscreen()}
/>

<div class="surface flex min-h-0 flex-1 flex-col">
  <Header title={channel.name} {server} {channel} live={screens.length} />

  {#if joined && people.length}
    <div
      bind:this={stage}
      class="flex min-h-0 flex-1 flex-col gap-2 p-2 {fullscreen
        ? 'fixed inset-0 z-30 bg-black !p-0'
        : ''}"
    >
      {#if call.status === "reconnecting"}
        <p
          class="flex items-center justify-center gap-2 rounded-md bg-warn/15 py-1 text-[0.86rem] text-amber-200"
          role="status"
        >
          <Icon name="offline" /> Connection lost. Reconnecting.
        </p>
      {/if}

      <div
        bind:clientWidth={width}
        bind:clientHeight={height}
        class="relative min-h-0 flex-1 overflow-hidden"
      >
        <div
          class="absolute inset-0 flex flex-wrap content-center justify-center"
          style:gap="{GAP}px"
        >
          {#if screens.length}
            {#each main as screen (screen.id)}
              <div style:width="{grid.width}px" style:height="{grid.height}px">
                <ScreenTile
                  {...screen}
                  focused={!!focus}
                  filled={fullscreen}
                  onfocus={shown.length > 1 ? () => toggleFocus(screen.id) : undefined}
                  onfill={() => toggleFill(screen.id)}
                />
              </div>
            {/each}
          {:else}
            {#each people as person (person.session)}
              <div style:width="{grid.width}px" style:height="{grid.height}px">
                <PersonTile {person} />
              </div>
            {/each}
          {/if}
        </div>
      </div>

      {#if screens.length && !fullscreen && (strip.length || showPeople)}
        <ul
          class="scroll-hidden flex w-full shrink-0 gap-2 self-center overflow-x-auto [justify-content:safe_center] p-px short:hidden"
          style:max-width="{gridWidth}px"
        >
          {#each strip as screen (screen.id)}
            <li class="h-18 w-32 shrink-0">
              <ScreenTile {...screen} small onfocus={() => toggleFocus(screen.id)} />
            </li>
          {/each}
          {#if showPeople}
            {#each people as person (person.session)}
              <li class="h-18 max-w-28 min-w-16 flex-1"><PersonTile {person} small /></li>
            {/each}
          {/if}
        </ul>
      {/if}

      {#if !fullscreen}
        <CallStatus>
          {#if call.sharing.length}
            <Button small icon="screen-share-off" onclick={() => app.stopSharing()}>
              <span class="@max-md:sr-only">{app.stopLabel}</span>
            </Button>
          {/if}
          {#if unwatched.length > 1}
            <Button small look="main" icon="eye" onclick={watchAll}>Watch all</Button>
          {/if}
          {#if screens.length}
            <IconButton
              icon="users"
              label={showPeople ? "Hide people" : "Show people"}
              pressed={showPeople}
              size="sm"
              onclick={() => save("stage-people", (showPeople = !showPeople))}
              class="short:hidden"
            />
          {/if}
        </CallStatus>
      {/if}
    </div>
  {:else}
    <div class="m-auto flex flex-col items-center gap-4 p-4 text-center">
      {#if people.length}
        <div class="flex -space-x-1.5">
          {#each people.slice(0, 8) as person (person.session)}
            <Avatar id={person.key} size="2.25rem" class="rounded-md ring-2 ring-gray-900" />
          {/each}
        </div>
        <p class="text-gray-300">
          {people.length === 1
            ? `${app.nameOf(people[0].key, server)} is`
            : `${people.length} people are`} in
          {channel.name}{screens.length
            ? `, ${screens.length === 1 ? "one screen" : `${screens.length} screens`} shared`
            : ""}
        </p>
      {:else}
        <Icon name="volume" size="2rem" class="text-gray-400" />
        <p class="text-gray-300">Nobody is in {channel.name}</p>
      {/if}
      {#if joined}
        <p class="animate-pulse text-[0.9rem] text-gray-400" role="status">Connecting</p>
        <Button onclick={() => app.leaveCall()}>Cancel</Button>
      {:else}
        <Button
          look="main"
          icon="phone"
          disabled={!server.online}
          onclick={() => app.joinCall(server.id, channel.id)}
        >
          {people.length ? "Join" : "Start a call"}
        </Button>
        {#if !server.online}<p class="text-[0.84rem] text-gray-400">
            Calls need a connection to the server.
          </p>{/if}
      {/if}
    </div>
  {/if}
</div>
