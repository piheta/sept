<script module lang="ts">
  import type { InviteCard } from "../../lib/types";

  /** What we read already, by link, so that it's there at once when a chat is opened again. */
  const read = new Map<string, InviteCard>();
  const MOST = 500;
</script>

<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import ServerIcon from "../ui/ServerIcon.svelte";

  type Props = {
    link: string;
    /** The server or private chat that the message with it is in, or "" if it's anywhere else. */
    server: string;
  };
  let { link, server: place }: Props = $props();

  // svelte-ignore state_referenced_locally
  let card = $state(read.get(link));
  let problem = $state("");
  let busy = $state(false);

  const known = $derived(card?.id ? app.find(card.id) : null);
  /** The server, if we are in it. */
  const ours = $derived(known?.out ? null : known);
  const server = $derived(ours ?? (card?.id ? card : null));
  const name = $derived(server?.name || "Invite to a server");
  const node = $derived((ours ?? card)?.node.replace(/:7378$/, ""));
  const line = $derived.by(() => {
    if (problem || !card) return problem || "Loading";
    if (card.problem === "ended") return "It doesn't work any more";
    return card.problem ? `${node} can't be reached` : node;
  });
  const button = $derived.by(() => {
    if (!card || problem || card.problem === "ended") return "";
    if (ours) return "Open";
    return card.problem ? "Try again" : card.id ? "Join" : "Show";
  });

  async function look(ask: boolean) {
    if (busy) return;
    busy = true;
    try {
      card = await backend.readInvite(place, link, ask);
      problem = "";
      if (read.size >= MOST) read.clear();
      if (card.id) read.set(link, card);
      else read.delete(link);
    } catch (err) {
      problem = reason(err);
    } finally {
      busy = false;
    }
  }

  async function join() {
    busy = true;
    const joined = await app.attempt("Couldn't join", async () =>
      app.openServer(await backend.joinServer(link)),
    );
    busy = false;
    if (!joined) await look(true); // it may have ended
  }

  function go() {
    if (busy) return;
    if (!card?.id) return look(true); // and then they see what they join
    if (!ours) return join();
    return app.openServer(ours.id);
  }

  /** Reads it once someone looks at it, and not while they only scroll past. */
  function whenSeen(node: HTMLElement) {
    let timer: ReturnType<typeof setTimeout>;
    const observer = new IntersectionObserver((entries) => {
      clearTimeout(timer);
      if (entries.at(-1)!.isIntersecting && !card?.id) timer = setTimeout(look, 200, false);
    });
    observer.observe(node);
    return () => {
      clearTimeout(timer);
      observer.disconnect();
    };
  }
</script>

<div
  role="group"
  aria-label={name}
  data-invite={link}
  class="card my-1 flex w-80 max-w-full items-center gap-2.5 bg-field p-2 text-[0.88rem] leading-snug select-none"
  {@attach whenSeen}
>
  {#if server}
    <ServerIcon {server} size="2.25rem" />
  {:else}
    <span class="flex size-9 shrink-0 items-center justify-center rounded-md bg-lift text-gray-400">
      <Icon name="server" />
    </span>
  {/if}
  <div class="min-w-0 flex-1">
    <p class="truncate" title={name}>{name}</p>
    <!-- All of the node's name, as one that is cut off could look like another. -->
    <p class="text-[0.76rem] text-gray-400 [overflow-wrap:anywhere]">{line}</p>
  </div>
  {#if button}
    <!-- The second click of two in a row was meant for what was there before, and so is a key that
    is still down. While it's busy it isn't disabled, as it would lose the focus. -->
    <Button
      small
      look={button === "Join" ? "main" : "glass"}
      class="aria-disabled:opacity-40"
      aria-disabled={busy}
      onclick={(e) => e.detail > 1 || go()}
      onkeydown={(e) => e.repeat && e.preventDefault()}
    >
      {button}
    </Button>
  {/if}
</div>
