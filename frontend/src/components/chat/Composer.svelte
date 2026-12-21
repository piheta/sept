<script lang="ts">
  import { untrack } from "svelte";
  import { app } from "../../lib/app.svelte";
  import type { Chat } from "../../lib/chat.svelte";
  import type { Draft } from "../../lib/drafts.svelte";
  import { codeFormat, encodeMentions, insert, listFormat, wrap } from "../../lib/editor";
  import { asText } from "../../lib/emotes";
  import { sizeLabel } from "../../lib/files";
  import type { IconName } from "../../lib/icons";
  import { plain } from "../../lib/markdown";
  import { justClosed } from "../../lib/overlay.svelte";
  import { usePane } from "../../lib/pane";
  import { backend } from "../../lib/services";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Editor from "./Editor.svelte";
  import EmotePicker from "./EmotePicker.svelte";
  import Typing from "./Typing.svelte";

  type Props = { chat: Chat; draft: Draft; name: string; oneditlast: () => void };
  let { chat, draft, name, oneditlast }: Props = $props();

  let input = $state<HTMLInputElement>();
  let node = $state<HTMLTextAreaElement>();
  let picking = $state<Element | null>(null);
  let lastTyping = 0;
  const pane = usePane();

  // Of two panes, only the active one takes the keyboard.
  $effect(() => {
    void draft.reply;
    void draft.files;
    if (untrack(() => app.pane) === pane) node?.focus();
  });

  $effect(() => {
    pane.mention = ({ name, key }) => {
      if (!node) return;
      draft.chosen.set(name, key);
      insert(node, `@${name} `);
    };
    return () => (pane.mention = null);
  });

  const formats: {
    icon: IconName;
    label: string;
    keys: string;
    run: (n: HTMLTextAreaElement) => void;
  }[] = [
    { icon: "bold", label: "Bold", keys: "mod+b", run: (n) => wrap(n, "**") },
    { icon: "italic", label: "Italic", keys: "mod+i", run: (n) => wrap(n, "*") },
    { icon: "underline", label: "Underline", keys: "mod+u", run: (n) => wrap(n, "__") },
    { icon: "strike", label: "Strikethrough", keys: "", run: (n) => wrap(n, "~~") },
    { icon: "code", label: "Code", keys: "mod+e", run: codeFormat },
    { icon: "list", label: "List", keys: "", run: listFormat },
  ];

  async function send() {
    const body = encodeMentions(draft.text.trim(), pane.server?.members ?? [], draft.chosen);
    if (!body && !draft.files.length) return;
    chat.firstUnread = "";
    lastTyping = 0;
    await draft.send(body);
  }

  function clear() {
    draft.text = "";
    for (const { id } of draft.files) draft.detach(id);
    node?.focus();
  }

  function onpaste(e: ClipboardEvent) {
    const { files, types } = e.clipboardData!;
    // Office programs put a picture of copied text next to the text.
    if (!files.length || types.includes("text/plain")) return;
    e.preventDefault();
    draft.attach(files);
  }

  function typing() {
    if (!draft.text.trim() || Date.now() - lastTyping < 3000) return;
    lastTyping = Date.now();
    void backend.typing(chat.server, chat.channel).catch(() => {});
  }

  function onkeydown(e: KeyboardEvent) {
    const format = formats.find((f) => f.keys && e.key.toLowerCase() === f.keys.at(-1));
    if (!node || !format || !(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return;
    e.preventDefault();
    format.run(node);
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="field relative shrink-0 rounded-lg px-2.5 py-2 [--field-shadow:var(--float)]"
  {onkeydown}
  {onpaste}
>
  <Typing />
  {#each draft.outgoing as out (out)}
    {const percent = $derived(Math.floor((100 * out.done) / out.total))}
    <div
      class="mb-1.5 flex items-center gap-2 border-b border-line pb-1 text-[0.84rem] text-gray-400"
    >
      <Icon name="paperclip" />
      <span class="truncate">Sending <strong class="text-gray-200">{out.label}</strong></span>
      <progress
        class="progress ml-auto w-24 shrink-0"
        max={out.total}
        value={out.done}
        aria-label="Sending {out.label}"
      ></progress>
      <span class="w-8 text-right tabular-nums">{percent}%</span>
      <IconButton icon="x" label="Cancel" size="xs" onclick={() => out.cancel()} />
    </div>
  {/each}
  {#if draft.reply}
    <div
      class="mb-1.5 flex items-center gap-2 border-b border-line pb-1 text-[0.84rem] text-gray-400"
    >
      <Icon name="reply" />
      <span class="truncate">
        Replying to <strong class="text-gray-200">{draft.reply.name}</strong>: {plain(
          draft.reply.text,
        ) || draft.reply.files[0]?.name}
      </span>
      <IconButton
        icon="x"
        label="Cancel reply"
        size="xs"
        class="ml-auto"
        onclick={() => (draft.reply = null)}
      />
    </div>
  {/if}

  <div class="flex items-center short:hidden" role="toolbar" aria-label="Formatting">
    {#each formats as format (format.icon)}
      <IconButton
        icon={format.icon}
        label={format.label}
        keys={format.keys}
        size="xs"
        onclick={() => node && format.run(node)}
      />
    {/each}
    <span class="mx-1 h-4 w-px bg-gray-200/10"></span>
    {@render emoteButton()}
    {@render attachButton()}
    <span class="ml-auto flex">
      <IconButton icon="trash" label="Clear" size="xs" onclick={clear} />
      <IconButton icon="send" label="Send" keys="enter" size="xs" onclick={send} />
    </span>
  </div>

  {#if draft.files.length}
    <ul class="scroll-thin flex gap-2 overflow-x-auto pt-1.5 pb-1" aria-label="Files to send">
      {#each draft.files as { id, file, preview } (id)}
        <li
          class="group relative h-16 shrink-0 overflow-hidden rounded-md bg-field {preview
            ? 'w-24'
            : 'w-48'}"
          title={file.name}
        >
          {#if preview}
            <img src={preview} alt={file.name} class="size-full object-cover" />
          {:else}
            <div class="flex h-full items-center gap-2 pr-7 pl-2.5">
              <Icon name="file" size="1.4rem" class="text-gray-400" />
              <div class="min-w-0 leading-tight">
                <p class="truncate text-[0.84rem]">{file.name}</p>
                <p class="text-[0.75rem] text-gray-400">{sizeLabel(file.size)}</p>
              </div>
            </div>
          {/if}
          <span class="absolute top-1 right-1 rounded-md bg-black/60">
            <IconButton
              icon="x"
              label="Remove {file.name}"
              size="xs"
              onclick={() => draft.detach(id)}
            />
          </span>
        </li>
      {/each}
    </ul>
  {/if}

  <div class="flex items-end">
    <div class="mt-1 min-w-0 flex-1 short:mt-0">
      <Editor
        bind:value={draft.text}
        bind:node
        chosen={draft.chosen}
        label="Message {name}"
        placeholder="Message {name}"
        maxHeight="max-h-[calc(50vh-2.5rem)]"
        slack="pb-9 short:pb-0"
        onsubmit={send}
        oncancel={draft.reply ? () => (draft.reply = null) : undefined}
        onup={oneditlast}
        ontype={typing}
      />
    </div>
    <span class="hidden short:flex">
      {@render emoteButton()}
      {@render attachButton()}
      <IconButton icon="send" label="Send" size="xs" onclick={send} />
    </span>
  </div>
</div>

<input
  bind:this={input}
  type="file"
  multiple
  hidden
  onchange={(e) => {
    draft.attach(e.currentTarget.files ?? []);
    e.currentTarget.value = ""; // or picking the same file again does nothing
  }}
/>

{#snippet attachButton()}
  <IconButton icon="paperclip" label="Attach files" size="xs" onclick={() => input?.click()} />
{/snippet}

{#snippet emoteButton()}
  <IconButton
    icon="smile"
    label="Emotes and emoji"
    size="xs"
    aria-haspopup="dialog"
    onclick={(e) => !justClosed() && (picking = e.currentTarget)}
  />
{/snippet}

{#if picking}
  <EmotePicker
    anchor={picking}
    onclose={() => (picking = null)}
    onpick={(pick) => {
      picking = null;
      if (node) insert(node, `${asText(pick)} `);
    }}
  />
{/if}
