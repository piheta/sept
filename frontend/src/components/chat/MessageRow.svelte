<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { mentions, plain } from "../../lib/markdown";
  import { copy, copyPicture, personMenu, pin } from "../../lib/menus";
  import { usePane } from "../../lib/pane";
  import { action, justClosed, openMenu, tip, type MenuItem } from "../../lib/overlay.svelte";
  import { colourOf } from "../../lib/roles";
  import { backend } from "../../lib/services";
  import { fullDate, longStamp, shortTimeOf, stamp } from "../../lib/time";
  import type { Message } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import EmotePicker from "./EmotePicker.svelte";
  import Markdown from "./Markdown.svelte";
  import MessageFile from "./MessageFile.svelte";
  import MessageEdit from "./MessageEdit.svelte";
  import Reactions from "./Reactions.svelte";

  type Props = {
    server: string;
    message: Message;
    /** Follows another message by the same person. */
    compact: boolean;
    flash: boolean;
    active: boolean;
    editing: boolean;
    onactive: (id: string) => void;
    onreply?: (message: Message) => void;
    onedit: (id: string) => void;
    onjump: (id: string) => void;
  };
  let {
    server,
    message,
    compact,
    flash,
    active,
    editing,
    onactive,
    onreply,
    onedit,
    onjump,
  }: Props = $props();
  const pane = usePane();

  const mine = $derived(message.key === app.me?.key);
  const deletes = $derived(mine || (!!pane.server && app.can(pane.server, "delete")));
  const aboutMe = $derived(
    mentions(message.text, app.me?.key ?? "-") || (!mine && message.reply?.key === app.me?.key),
  );

  let picking = $state<Element | null>(null);

  const react = (emote: string, on: boolean) =>
    app.attempt("Couldn't react", () => backend.react(server, message.id, emote, on));

  const saveFile = (index: number) =>
    app.attempt("Couldn't save the file", () => backend.saveFile(server, message.id, index));

  function remove() {
    app.dialog = { kind: "delete-message", server, message };
  }

  let hadSelection = false;

  function menu(e: MouseEvent) {
    // A right click on selected text should keep its normal meaning.
    if (hadSelection) return;
    // WebKit on a Mac selects the word under the pointer before this event.
    getSelection()?.removeAllRanges();
    // Also opens from a picture that is shown large. That has to go before we can reply.
    const viewer = (e.target as Element).closest("dialog");
    const leaving = (run: () => void) => () => {
      viewer?.close();
      run();
    };
    const items: MenuItem[] = [];
    if (onreply) {
      items.push(
        action(
          "Reply",
          "reply",
          leaving(() => onreply(message)),
        ),
      );
    }
    if (message.text)
      items.push(action("Copy text", "copy", () => void copy("message", message.text)));
    const picture = (e.target as Element).closest("figure, dialog")?.querySelector("img");
    if (picture) items.push(action("Copy picture", "copy", () => void copyPicture(picture.src)));
    const invite = (e.target as Element).closest<HTMLElement>("[data-invite]")?.dataset.invite;
    if (invite) items.push(action("Copy invite", "copy", () => void copy("invite", invite)));
    message.files.forEach(({ name }, i) =>
      items.push(action(`Save ${name}`, "download", () => void saveFile(i))),
    );
    if (pane.server && !pane.server.peer) items.push(pin(pane.server, message));
    if (mine) {
      items.push(
        action(
          "Edit",
          "pencil",
          leaving(() => onedit(message.id)),
        ),
      );
    }
    if (deletes) {
      items.push({ type: "line" }, action("Delete", "trash", leaving(remove), true));
    }
    openMenu(e, "Message", items);
  }

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    if (e.target !== e.currentTarget || e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "r" && onreply) onreply(message);
    else if (e.key === "e" && mine) onedit(message.id);
    else if (e.key === "c" && message.text) void copy("message", message.text);
    else if ((e.key === "Delete" || e.key === "Backspace") && deletes) remove();
    else return;
    e.preventDefault();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
<article
  id="message-{message.id}"
  tabindex={active ? 0 : -1}
  aria-label="{message.name}, {fullDate(message.sentAt)}"
  class="group relative flex rounded-md outline-none hover:bg-[linear-gradient(rgb(255_255_255/0.035),rgb(255_255_255/0.035))] {compact
    ? ''
    : 'mt-4 first:mt-0'} {aboutMe ? 'bg-warn/5' : ''} {flash ? 'animate-flash' : ''}"
  onpointerenter={() => onactive(message.id)}
  onfocusin={() => onactive(message.id)}
  onpointerdown={() => (hadSelection = !!getSelection()?.toString())}
  oncontextmenu={menu}
  {onkeydown}
>
  {#if compact}
    <time
      class="absolute left-1 mt-[0.25rem] text-[0.75rem] text-gray-400 tabular-nums opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
      datetime={new Date(message.sentAt).toISOString()}
    >
      {shortTimeOf(message.sentAt)}
    </time>
  {:else}
    <button
      type="button"
      class="h-10 shrink-0 rounded-md"
      aria-label={message.name}
      tabindex="-1"
      onclick={(e) => personMenu(e, message.key, pane.server, pane)}
      oncontextmenu={(e) => personMenu(e, message.key, pane.server, pane)}
    >
      <Avatar id={message.key} />
    </button>
  {/if}

  <div class="min-w-0 flex-1 pr-2 {compact ? 'pl-12' : 'pl-2'}">
    {#if !compact}
      <h3 class="flex items-baseline leading-none">
        <button
          type="button"
          tabindex="-1"
          class="truncate pb-0.5 text-[0.906rem] font-semibold hover:underline"
          style:color={colourOf(pane.server, message.key)}
          onclick={(e) => personMenu(e, message.key, pane.server, pane)}
        >
          {message.name}
        </button>
        <time
          class="ml-2 shrink-0 text-[0.75rem] text-gray-400 tabular-nums"
          datetime={new Date(message.sentAt).toISOString()}
          title={fullDate(message.sentAt)}
        >
          {stamp(message.sentAt)}
        </time>
      </h3>
    {/if}

    {#if message.reply}
      {const reply = $derived(message.reply)}
      <button
        type="button"
        class="my-0.5 flex max-w-full items-center gap-1.5 rounded-md text-left text-[0.8rem] text-gray-400 hover:text-gray-200"
        onclick={() => onjump(reply.id)}
      >
        <Icon name="reply" />
        <span class="shrink-0">{reply.name}</span>
        <span class="truncate {reply.text ? '' : 'italic'}">
          {plain(reply.text) || "Message not available"}
        </span>
      </button>
    {/if}

    {#if editing}
      <MessageEdit {server} {message} onremove={remove} onclose={() => onedit("")} />
    {:else}
      {#if message.text}
        <div
          class="selectable text-[0.9375rem] leading-[1.45] [overflow-wrap:anywhere] text-gray-200 {message.pending
            ? 'opacity-55'
            : ''}"
        >
          <Markdown text={message.text} {server} />
        </div>
      {/if}
      {#if message.files.length}
        <div class="my-1 flex flex-wrap items-start gap-1.5">
          {#each message.files as file, index (index)}
            <MessageFile
              {server}
              message={message.id}
              {index}
              {file}
              onsave={() => saveFile(index)}
            />
          {/each}
        </div>
      {/if}
      {#if message.pending || message.from || message.edited}
        <span class="flex items-center gap-2 text-[0.7rem] text-gray-400">
          {#if message.pending}
            <span
              {@attach tip(
                pane.server?.peer
                  ? `Sends when ${app.nameOf(pane.server.peer, pane.server)} can be reached`
                  : "Sends when you're back online",
              )}
              class="flex items-center gap-1"
            >
              <Icon name="clock" /> Waiting to send
            </span>
          {/if}
          {#if message.from}
            <span {@attach tip(longStamp(message.from))}>from {stamp(message.from)}</span>
          {/if}
          {#if message.edited}
            <span {@attach tip(longStamp(message.edited))}>edited</span>
          {/if}
        </span>
      {/if}
      {#if message.reactions.length}
        <Reactions reactions={message.reactions} onreact={react} />
      {/if}
    {/if}
  </div>

  {#if (active || picking) && !editing}
    <div
      class="floating absolute -top-4 right-2 z-10 flex gap-0.5 rounded-md p-1 {picking
        ? ''
        : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100 group-has-focus-visible:opacity-100'}"
    >
      <IconButton
        icon="smile-plus"
        label="Add reaction"
        size="sm"
        corners="sm"
        aria-haspopup="dialog"
        onclick={(e) => !justClosed() && (picking = e.currentTarget)}
      />
      {#if onreply}
        <IconButton
          icon="reply"
          label="Reply"
          keys="r"
          size="sm"
          corners="sm"
          onclick={() => onreply(message)}
        />
      {/if}
      {#if message.text}
        <IconButton
          icon="copy"
          label="Copy text"
          keys="c"
          size="sm"
          corners="sm"
          onclick={() => copy("message", message.text)}
        />
      {/if}
      {#if mine}
        <IconButton
          icon="pencil"
          label="Edit"
          keys="e"
          size="sm"
          corners="sm"
          onclick={() => onedit(message.id)}
        />
      {/if}
      {#if deletes}
        <IconButton
          icon="trash"
          label="Delete"
          tone="bad"
          size="sm"
          corners="sm"
          onclick={remove}
        />
      {/if}
    </div>
  {/if}
</article>

{#if picking}
  <EmotePicker
    anchor={picking}
    onclose={() => (picking = null)}
    onpick={(pick) => {
      picking = null;
      void react(pick.value, true);
    }}
  />
{/if}
