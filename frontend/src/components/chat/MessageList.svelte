<script lang="ts">
  import { tick, untrack } from "svelte";
  import { app } from "../../lib/app.svelte";
  import type { Chat } from "../../lib/chat.svelte";
  import { usePane } from "../../lib/pane";
  import { dayLabel, sameDay } from "../../lib/time";
  import type { Message } from "../../lib/types";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";
  import MessageRow from "./MessageRow.svelte";

  type Props = {
    chat: Chat;
    name: string;
    /** A line under the picture of an empty chat, where there's something to explain. */
    empty?: string;
    editing: string;
    /** Where we can write. */
    onreply?: (message: Message) => void;
    onedit: (id: string) => void;
  };
  let { chat, name, empty = "", editing, onreply, onedit }: Props = $props();

  const GROUP_MS = 60_000;
  const pane = usePane();

  /** Null again once the list is gone, which loading and late events can outlive. */
  let scroller: HTMLDivElement;
  let active = $state("");
  let stuck = true;
  let placed = false;

  const toBottom = () => (scroller.scrollTop = scroller.scrollHeight);

  function measure() {
    stuck = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 48;
    if (stuck !== pane.atPresent) {
      pane.atPresent = stuck;
      app.seen();
    }
  }

  async function older() {
    const fromBottom = scroller.scrollHeight - scroller.scrollTop;
    if (!(await chat.older())) return;
    await tick();
    if (scroller) scroller.scrollTop = scroller.scrollHeight - fromBottom;
  }

  function onscroll() {
    if (!placed || !scroller) return;
    measure();
    if (scroller.scrollTop < 300)
      void older().catch((err) => app.fail("Couldn't load older messages", err));
  }

  // First paint: start at the unread divider if it is above the fold.
  $effect(() => {
    if (chat.loading || placed) return;
    toBottom();
    const divider = scroller.querySelector("[data-unread]");
    if (divider && divider.getBoundingClientRect().top < scroller.getBoundingClientRect().top) {
      scroller.scrollTop +=
        divider.getBoundingClientRect().top - scroller.getBoundingClientRect().top - 24;
    }
    placed = true;
    measure();
  });

  // Sending a message brings us back to the newest ones.
  let newestAt = 0;
  $effect(() => {
    const last = chat.messages.at(-1);
    const sent = placed && last?.key === app.me?.key && (last?.sentAt ?? 0) > newestAt;
    newestAt = last?.sentAt ?? 0;
    if (!sent) return;
    toBottom();
    measure();
  });

  $effect(() => {
    const id = chat.target;
    if (!id) return;
    untrack(() => {
      active = id;
      scroller.querySelector(`#message-${CSS.escape(id)}`)?.scrollIntoView({ block: "center" });
      setTimeout(() => chat.target === id && (chat.target = ""), 2000);
    });
  });

  function follow(content: HTMLElement) {
    const observer = new ResizeObserver(() => {
      if (placed && stuck) toBottom();
    });
    observer.observe(content);
    // `scroller` isn't bound yet when this runs.
    observer.observe(content.parentElement!);
    return () => observer.disconnect();
  }

  function onkeydown(e: KeyboardEvent) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    const row = (e.target as Element).closest("article");
    if (!step || !row || e.target !== row) return;
    const at = chat.messages.findIndex((m) => `message-${m.id}` === row.id);
    const next = chat.messages[at + step];
    if (!next) return;
    e.preventDefault();
    const node = scroller.querySelector<HTMLElement>(`#message-${CSS.escape(next.id)}`);
    node?.focus({ preventScroll: true });
    node?.scrollIntoView({ block: "nearest" });
  }

  async function jump(id: string) {
    if (!(await chat.jump(id)))
      app.toast("info", "Not found", "The original message was deleted or isn't here yet.");
  }

  const tabStop = $derived(
    chat.messages.some((m) => m.id === active) ? active : (chat.messages.at(-1)?.id ?? ""),
  );
</script>

<div class="relative min-h-0 flex-1">
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    bind:this={scroller}
    role="log"
    aria-label="Messages in {name}"
    class="scroll-hidden h-full [mask-image:linear-gradient(transparent,#000_12px,#000_calc(100%-12px),transparent)] overflow-x-hidden overflow-y-auto [overflow-anchor:none]"
    {onscroll}
    {onkeydown}
  >
    <div class="flex min-h-full flex-col justify-end p-2 pr-[0.1rem]" {@attach follow}>
      {#if chat.loading}
        <span class="sr-only" role="status">Loading messages</span>
      {:else if chat.error}
        <div class="m-auto flex flex-col items-center gap-3 text-center text-gray-300">
          <p>
            Couldn't load messages.<br /><span class="text-[0.85rem] text-gray-400">
              {chat.error}
            </span>
          </p>
          <Button onclick={() => chat.open()}>Try again</Button>
        </div>
      {:else}
        {#if chat.hasOlder}
          <p class="py-4 text-center text-[0.82rem] text-gray-400">Loading older messages</p>
        {:else if !chat.messages.length}
          <!-- Two empty bubbles, theirs and yours, the one you haven't written yet dashed. -->
          <div class="m-auto flex animate-appear flex-col items-center gap-3 py-6 text-center">
            <svg
              role="img"
              aria-label="No messages yet"
              viewBox="0 0 72 54"
              class="w-18 text-gray-500 opacity-60"
              fill="none"
              stroke="currentColor"
              stroke-width="1.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M14 4H30A10 10 0 0 1 30 24H16L9 29L10.5 22.8A10 10 0 0 1 14 4Z" />
              <path
                d="M42 26H58A10 10 0 0 1 61.5 45.4L63 51L56 46H42A10 10 0 0 1 42 26Z"
                stroke-dasharray="3 3.5"
              />
            </svg>
            {#if empty}<p class="max-w-64 text-[0.85rem] text-gray-400">{empty}</p>{/if}
          </div>
        {/if}

        {#each chat.messages as message, i (message.id)}
          {const before = $derived(chat.messages[i - 1])}
          {const newDay = $derived(!before || !sameDay(before.sentAt, message.sentAt))}
          {const unread = $derived(message.id === chat.firstUnread)}
          {#if newDay || unread}
            <div
              class="mt-4 mr-2 -mb-1.5 flex items-center gap-2.5 text-[0.7rem] {unread
                ? 'text-rose-300'
                : 'text-gray-400'}"
              data-unread={unread ? "" : undefined}
            >
              <span class="h-px flex-1 {unread ? 'bg-bad/30' : 'bg-line'}"></span>
              {newDay ? dayLabel(message.sentAt) : ""}{newDay && unread ? " · " : ""}{unread
                ? "New"
                : ""}
              <span class="h-px flex-1 {unread ? 'bg-bad/30' : 'bg-line'}"></span>
            </div>
          {/if}
          <MessageRow
            server={chat.server}
            {message}
            compact={!newDay &&
              !unread &&
              !message.reply &&
              before?.key === message.key &&
              message.sentAt - before.sentAt < GROUP_MS}
            flash={chat.target === message.id}
            active={tabStop === message.id}
            editing={editing === message.id}
            onactive={(id) => (active = id)}
            {onreply}
            {onedit}
            onjump={jump}
          />
        {/each}
      {/if}
    </div>
  </div>

  {#if !pane.atPresent && !chat.loading}
    <button
      type="button"
      class="floating absolute right-3 bottom-2 flex h-8 animate-appear items-center gap-1.5 rounded-full px-3 text-[0.85rem] hover:bg-gray-800"
      onclick={() => {
        chat.firstUnread = "";
        toBottom();
      }}
    >
      {pane.channel?.unread ? `${pane.channel.unread} new` : "Jump to present"}
      <Icon name="arrow-down" />
    </button>
  {/if}
</div>
