<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { screensOf } from "../../lib/live";
  import { personMenu } from "../../lib/menus";
  import { call } from "../../lib/services";
  import type { Channel, Participant, Server } from "../../lib/types";
  import ScreenCard from "../call/ScreenCard.svelte";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";

  type Props = {
    server: Server;
    channel: Channel;
    people: Participant[];
    /** Whether we are in there ourselves. */
    joined: boolean;
  };
  let { server, channel, people, joined }: Props = $props();

  /** Whose screen shows in a card, by session. */
  let shown = $state("");
  const card = $derived(
    joined ? null : people.find((p) => p.session === shown && screensOf(p).length),
  );
  // Or it would come up by itself when they share again, or when we leave the call.
  $effect(() => {
    if (!card) shown = "";
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => () => clearTimeout(timer));

  /** Asks for the pictures while the card waits, so that they are there when it opens. */
  function look(person: Participant) {
    if (!joined) app.lookAt(server.id, screensOf(person));
    show(person.session);
  }

  /** Not at once, for a pointer that only passes, or that is on its way from the icon to the card. */
  function show(session: string, delay = 100) {
    clearTimeout(timer);
    timer = setTimeout(() => (shown = session), delay);
  }
  const hide = (delay = 200) => show("", delay);

  function menu(e: MouseEvent, person: Participant) {
    hide(0);
    personMenu(e, person.key, server);
  }

  function onkeydowncapture(e: KeyboardEvent) {
    if (!card || e.key !== "Escape") return;
    e.preventDefault(); // it closes nothing else
    // Its button may have the focus, which would be lost with it.
    document.activeElement?.closest("li")?.querySelector<HTMLElement>("[data-row]")?.focus();
    hide(0);
  }
</script>

<svelte:window {onkeydowncapture} />

<ul class="pb-1 pl-8">
  {#each people as person (person.session)}
    {const speaking = $derived(!!call.speaking[person.session])}
    {let icon = $state<HTMLElement>()}
    <!-- With the keyboard, the card is there while the row has the focus, and its button comes next. -->
    <li
      onfocusin={(e) => (e.target as Element).matches(":focus-visible") && look(person)}
      onfocusout={() => hide()}
    >
      <button
        type="button"
        data-row
        class="flex h-6.5 w-full items-center rounded-md px-[0.3rem] text-left text-[0.82rem] hover:bg-hover {speaking
          ? 'text-white'
          : 'text-gray-400'}"
        aria-haspopup="menu"
        onclick={(e) => menu(e, person)}
        oncontextmenu={(e) => menu(e, person)}
      >
        <Avatar id={person.key} size="1.125rem" class="mr-2" {speaking} />
        <span class="truncate">{app.nameOf(person.key, server)}</span>
        <span class="ml-auto flex shrink-0 items-center gap-1 pr-1 pl-1.5 text-gray-400">
          {#if person.deafened}
            <Icon name="headphones-off" /><span class="sr-only">Deafened</span>
          {:else if person.muted}
            <Icon name="mic-off" /><span class="sr-only">Muted</span>
          {/if}
          {#if person.shares.some((s) => s.kind === "camera")}
            <Icon name="video" /><span class="sr-only">Camera on</span>
          {/if}
          {#if screensOf(person).length}
            <!-- As high as the row, so that the pointer finds it. -->
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <span
              bind:this={icon}
              class="-my-1.5 -mr-1 -ml-0.5 flex h-6.5 items-center pr-1 pl-0.5"
              onpointerenter={(e) => e.pointerType === "mouse" && look(person)}
              onpointerleave={() => hide()}
            >
              <Icon name="monitor" class="text-bad" /><span class="sr-only">Sharing a screen</span>
            </span>
          {/if}
        </span>
      </button>
      {#if icon && card === person}
        <ScreenCard
          {server}
          {channel}
          {person}
          anchor={icon}
          onhover={(over) => (over ? show(person.session, 0) : hide())}
        />
      {/if}
    </li>
  {/each}
</ul>
