<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { usePane } from "../../lib/pane";
  import { inOpenBlock, insert, newLine } from "../../lib/editor";
  import { asText, findPicks, rememberPick, type Pick } from "../../lib/emotes";
  import type { Member } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Emote from "../ui/Emote.svelte";
  import Popover from "../ui/Popover.svelte";

  type Props = {
    value: string;
    node?: HTMLTextAreaElement;
    label: string;
    placeholder?: string;
    /** Names picked from the mention list, with their keys. */
    chosen: Map<string, string>;
    maxHeight: string;
    /** Padding that keeps some room under the last line. */
    slack?: string;
    focus?: boolean;
    onsubmit: () => void;
    oncancel?: () => void;
    onup?: () => void;
    ontype?: () => void;
  };
  let {
    value = $bindable(),
    node = $bindable(),
    label,
    placeholder = "",
    chosen,
    maxHeight,
    slack = "",
    focus = false,
    onsubmit,
    oncancel,
    onup,
    ontype,
  }: Props = $props();
  const pane = usePane();

  type Option = { kind: "emote"; pick: Pick } | { kind: "member"; member: Member };

  const listId = $props.id();
  let options = $state.raw<Option[]>([]);
  let current = $state(0);
  let length = 0;

  function suggest() {
    options = [];
    current = 0;
    if (!node || node.selectionStart !== node.selectionEnd) return;
    const before = node.value.slice(0, node.selectionStart);
    const emote = /(?:^|[^\w:]):(\w{2,24})$/.exec(before);
    const mention = /(?:^|\s)@([^\s@]{0,24})$/.exec(before);
    if (emote) {
      length = emote[1].length + 1;
      options = findPicks(emote[1], 8).map((pick) => ({ kind: "emote", pick }));
    } else if (mention) {
      length = mention[1].length + 1;
      const q = mention[1].toLowerCase();
      options = (pane.server?.members ?? [])
        .filter(
          (m) =>
            m.name
              .toLowerCase()
              .split(/\s/)
              .some((w) => w.startsWith(q)) && m.key !== app.me?.key,
        )
        .sort((a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name))
        .slice(0, 8)
        .map((member) => ({ kind: "member", member }));
    }
  }

  function accept(option: Option) {
    if (!node) return;
    node.setSelectionRange(node.selectionStart - length, node.selectionStart);
    if (option.kind === "member") {
      chosen.set(option.member.name, option.member.key);
      insert(node, `@${option.member.name} `);
    } else {
      rememberPick(option.pick.value);
      insert(node, `${asText(option.pick)} `);
    }
    options = [];
  }

  function onkeydown(e: KeyboardEvent) {
    // Enter that confirms an input method's composition must not send.
    if (e.isComposing) return;
    if (options.length) {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (step) {
        e.preventDefault();
        current = (current + step + options.length) % options.length;
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        accept(options[current]);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        options = [];
        return;
      }
    }
    if (e.key === "Enter" && node && (e.shiftKey || inOpenBlock(value, node.selectionStart))) {
      if (newLine(node)) e.preventDefault();
    } else if (e.key === "Enter") {
      e.preventDefault();
      onsubmit();
    } else if (e.key === "Escape" && oncancel) {
      e.preventDefault();
      e.stopPropagation();
      oncancel();
    } else if (e.key === "ArrowUp" && !value && onup) {
      e.preventDefault();
      onup();
    }
  }
</script>

<div class="relative grid {maxHeight}">
  <!-- The hidden copy sizes the grid cell, so the textarea grows with its text. -->
  <div
    class="invisible col-start-1 row-start-1 min-h-6 overflow-hidden break-words whitespace-pre-wrap text-[0.95rem] leading-6 {slack}"
    aria-hidden="true"
  >
    {value + "\u200b"}
  </div>
  <textarea
    bind:this={node}
    bind:value
    rows="1"
    aria-label={label}
    aria-autocomplete="list"
    aria-controls={options.length ? listId : undefined}
    {placeholder}
    class="scroll-thin col-start-1 row-start-1 h-full w-full resize-none bg-transparent text-[0.95rem] leading-6 break-words"
    {onkeydown}
    oninput={() => {
      suggest();
      ontype?.();
    }}
    onclick={suggest}
    onblur={() => (options = [])}
    {@attach (textarea) => {
      if (!focus) return;
      textarea.focus({ preventScroll: true });
      textarea.setSelectionRange(textarea.value.length, textarea.value.length);
    }}></textarea>
</div>

{#if options.length && node}
  {#key options}
    <Popover
      anchor={node}
      side="top"
      role="listbox"
      mode="manual"
      label="Suggestions"
      onclose={() => {}}
    >
      <div id={listId} class="w-64 p-1">
        {#each options as option, i (i)}
          <button
            type="button"
            role="option"
            tabindex="-1"
            aria-selected={i === current}
            class="flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[0.9rem] {i ===
            current
              ? 'bg-white/10'
              : ''}"
            onpointerdown={(e) => {
              // Keeps the caret in the textarea.
              e.preventDefault();
              accept(option);
            }}
            onpointerenter={() => (current = i)}
          >
            {#if option.kind === "emote"}
              <Emote value={option.pick.value} size="1.3rem" />
              <span class="truncate">
                {option.pick.url ? `:${option.pick.name}:` : option.pick.name}
              </span>
            {:else}
              <Avatar id={option.member.key} size="1.3rem" />
              <span class="truncate">{option.member.name}</span>
              {#if !option.member.online}<span class="ml-auto text-[0.78rem] text-gray-400">
                  offline
                </span>{/if}
            {/if}
          </button>
        {/each}
      </div>
    </Popover>
  {/key}
{/if}
