<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { screensOf } from "../../lib/live";
  import type { Anchor } from "../../lib/overlay.svelte";
  import { agoOf } from "../../lib/time";
  import type { Channel, Participant, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import Popover from "../ui/Popover.svelte";

  type Props = {
    server: Server;
    channel: Channel;
    person: Participant;
    anchor: Anchor;
    /** The pointer came into the card, or left it. */
    onhover: (over: boolean) => void;
  };
  let { server, channel, person, anchor, onhover }: Props = $props();

  const screens = $derived(screensOf(person));

  /** While the card is open, its pictures get older, and one that was missing may have come. */
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => {
      now = Date.now();
      app.lookAt(server.id, screens);
    }, 5000);
    return () => clearInterval(timer);
  });

  const join = () =>
    app.joinCall(
      server.id,
      channel.id,
      screens.map((s) => s.id),
    );
</script>

<!-- What someone shares in a call that we aren't in. It isn't live, see STILL in picture.ts. -->
<Popover {anchor} side="right" mode="manual" label="{app.nameOf(person.key, server)}'s screen">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="flex max-h-[calc(100vh-1rem)] w-56 flex-col gap-1.5 p-1.5"
    onpointerenter={() => onhover(true)}
    onpointerleave={() => onhover(false)}
  >
    <div class="scroll-thin flex min-h-0 flex-col gap-1.5 overflow-y-auto">
      {#each screens as screen (screen.id)}
        {const still = $derived(app.stills[`${server.id}/${screen.id}`])}
        <div
          class="relative flex aspect-video w-full shrink-0 items-center justify-center overflow-hidden rounded-md bg-black/45"
        >
          {#if still}
            {const age = $derived(agoOf(still.at, now))}
            <img
              src={still.url}
              decoding="sync"
              alt="The screen, {age}"
              class="size-full object-contain"
            />
            <span
              aria-hidden="true"
              class="absolute bottom-1 left-1 rounded-md bg-black/55 px-1.5 text-[0.78rem] leading-5"
            >
              {age}
            </span>
          {:else}
            <Avatar id={person.key} size="2.25rem" />
          {/if}
        </div>
      {/each}
    </div>
    <Button small look="main" icon="phone" onclick={join}>Join</Button>
  </div>
</Popover>
