<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { overlay } from "../../lib/overlay.svelte";
  import { arrange } from "../../lib/grid";
  import { popouts } from "../../lib/popouts.svelte";
  import { call } from "../../lib/services";
  import { load, save } from "../../lib/storage";
  import type { Channel, Participant, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Header from "../Header.svelte";
  import CallStatus from "./CallStatus.svelte";
  import PersonTile from "./PersonTile.svelte";
  import ScreenTile from "./ScreenTile.svelte";

  let { server, channel }: { server: Server; channel: Channel } = $props();

  /** A screen or a person, and what of theirs can be made large. */
  interface Tile {
    id: string;
    share: string;
    screen?: { id: string; owner: string };
    person?: Participant;
  }

  const joined = $derived(
    call.status !== "idle" && call.server === server.id && call.channel === channel.id,
  );
  const people = $derived(server.calls.find((c) => c.channel === channel.id)?.participants ?? []);
  const screens = $derived(
    people.flatMap((p) =>
      p.shares.filter((s) => s.kind === "screen").map((s) => ({ id: s.id, owner: p.key })),
    ),
  );
  const on = $derived(
    screens.filter((s) => call.watching.includes(s.id) || call.sharing.includes(s.id)),
  );
  /** Those in a window of their own leave their room here to the others. */
  const shown = $derived(on.filter((s) => !popouts.has(s.id)));

  const unwatched = $derived(screens.filter((s) => !on.includes(s)).map((s) => s.id));
  const watchAll = () => unwatched.forEach((id) => call.watch(id));

  let showPeople = $state(load("stage-people", true));
  let stage = $state<HTMLElement>();
  let width = $state(0);
  let height = $state(0);
  let fullscreen = $state(false);
  let awake = $state(!document.hidden);

  const tiles = $derived<Tile[]>([
    ...screens.map((s) => ({ id: s.id, share: shown.includes(s) ? s.id : "", screen: s })),
    ...people.map((p) => ({ id: p.session, share: app.cameraOf(p), person: p })),
  ]);
  /** Small windows have no room for a strip. */
  const roomy = $derived(height >= 240 && !fullscreen);
  const large = $derived(tiles.find((t) => t.share && t.share === app.picked));
  /** Big tiles: what was picked, else everything, else the screens that are on or could be. */
  const big = $derived.by(() => {
    if (large) return [large];
    if (!screens.length) return tiles;
    if (app.even) return tiles.filter((t) => t.screen || showPeople);
    return tiles.filter((t) => t.screen && (t.share || !shown.length));
  });
  const others = $derived(
    tiles.filter((t) => !big.includes(t) && (t.screen || showPeople || !screens.length)),
  );
  const small = $derived(roomy ? others : []);
  const layout = $derived(
    arrange(
      big.length,
      small.filter((t) => t.screen).length,
      small.filter((t) => t.person).length,
      { width, height },
      screens.length || large ? 16 / 9 : 4 / 3,
    ),
  );
  /**
   * One list, in which tiles only move: a video that starts over would flicker. Each
   * knows its place, since one that is about to go can't look it up any more.
   */
  const placed = $derived.by(() => {
    const boxes = new Map([...big, ...small].map((t, i) => [t, layout.boxes[i]]));
    return tiles.flatMap((tile) => {
      const box = boxes.get(tile);
      return box ? { tile, box, isBig: big.includes(tile) } : [];
    });
  });

  // Tiles glide when others become big, but not while the window changes size.
  const bigIds = $derived(big.map((t) => t.id).join());
  let gliding = $state(false);
  let before = "";
  $effect.pre(() => {
    if (before === bigIds) return;
    gliding = before !== "";
    before = bigIds;
    const timer = setTimeout(() => (gliding = false), 300);
    return () => clearTimeout(timer);
  });

  // Beside the stage of our call there can be one for another channel, which has no say.
  $effect(() => {
    if (!joined) return;
    const cameras = awake && big.some((t) => t.person);
    call.setView(cameras ? (large?.share ?? "all") : "");
  });
  $effect(() => {
    if (joined) return () => call.setView("");
  });

  /** The screen that a double click began on, and `app.even` before its first click. */
  let filling = "";
  let even = false;

  /** The second click of a double click can land on something that just moved there. */
  function onclickcapture(e: MouseEvent) {
    if (e.detail > 1) {
      if (filling) e.stopPropagation();
      return;
    }
    filling = (e.target as HTMLElement).dataset.screen ?? "";
    even = app.even;
  }

  function ondblclick() {
    if (!filling) return;
    app.even = even; // the first click may have changed it
    void toggleFill(filling);
  }

  /** Makes a tile large, or shows all of them again. */
  function pick(e: MouseEvent, share: string, alone: boolean) {
    if (e.detail > 1) return;
    if (alone) showAll();
    else app.picked = share;
  }

  function showAll() {
    app.picked = "";
    app.even = screens.length > 0; // or the first screen would start out small
  }

  function onbackground(e: MouseEvent) {
    if (fullscreen || e.detail > 1 || (e.target as Element).closest("button, [data-tile]")) return;
    showAll();
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    if (document.querySelector("[popover=auto]:popover-open")) return; // it closes that
    if (fullscreen) void leaveFullscreen();
    // Not while writing in a chat beside the call.
    else if (!app.dialog && (e.target === document.body || stage?.contains(e.target as Node)))
      showAll();
  }

  async function toggleFill(id: string) {
    if (fullscreen) return leaveFullscreen();
    app.picked = id;
    // The whole page, as nothing outside of what is full screen can be clicked, such as
    // menus. The stage fills it, also where a webview has the API switched off.
    if (document.fullscreenEnabled) {
      await app.attempt("Couldn't go full screen", () =>
        document.documentElement.requestFullscreen(),
      );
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
    const gone = !shown.length || popouts.has(app.picked);
    if (fullscreen && (!joined || gone)) void leaveFullscreen();
  });
</script>

<svelte:document
  onfullscreenchange={() => {
    fullscreen = !!document.fullscreenElement;
    overlay.menu = null; // what it was opened on has moved
  }}
  onvisibilitychange={() => (awake = !document.hidden)}
/>
<svelte:window {onkeydown} />

<div class="surface flex min-h-0 flex-1 flex-col">
  <Header title={channel.name} {server} {channel} live={screens.length} />

  {#if joined && (people.length || call.status === "reconnecting")}
    <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
    <div
      bind:this={stage}
      {onclickcapture}
      onclick={onbackground}
      {ondblclick}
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
        class="scroll-hidden min-h-0 flex-1 overflow-x-auto overflow-y-hidden"
      >
        <!-- Big tiles stay in view while the strip below them scrolls sideways. -->
        <ul class="grid h-full" style:width="{layout.width}px">
          {#each placed as { tile, box, isBig } (tile.id)}
            {const alone = $derived(isBig && big.length === 1)}
            {const share = $derived(tile.screen?.id ?? tile.share)}
            {const onpick = $derived(
              alone && (fullscreen || !others.length)
                ? undefined
                : (e: MouseEvent) => pick(e, share, alone),
            )}
            <li
              data-tile
              class="[grid-area:1/1] {isBig ? 'sticky left-0 z-1' : ''} {gliding
                ? 'transition-[translate,width,height] duration-250 ease-out'
                : ''}"
              style:width="{box.width}px"
              style:height="{box.height}px"
              style:translate="{box.x}px {box.y}px"
            >
              {#if tile.screen}
                <ScreenTile
                  {...tile.screen}
                  small={!isBig}
                  filled={fullscreen}
                  {alone}
                  {onpick}
                  onfill={isBig ? () => toggleFill(tile.id) : undefined}
                />
              {:else if tile.person}
                <PersonTile person={tile.person} small={!isBig} {awake} {onpick} />
              {/if}
            </li>
          {/each}
        </ul>
      </div>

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
            <Avatar id={person.key} size="2.25rem" class="ring-2 ring-gray-900" />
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
