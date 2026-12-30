<script lang="ts">
  import { justClosed } from "../../lib/overlay.svelte";
  import { clockOf, timeFrom } from "../../lib/time";
  import Icon from "./Icon.svelte";
  import IconButton from "./IconButton.svelte";
  import Options from "./Options.svelte";

  /** A field for a time, as 20:30. People can type any, or pick one from the list. */
  type Props = { label: string; value: string };
  let { label, value = $bindable() }: Props = $props();

  const id = $props.id();
  const options = Array.from({ length: 48 }, (_, i) => {
    const value = `${String(i >> 1).padStart(2, "0")}:${i % 2 ? "30" : "00"}`;
    return { value, label: clockOf(value) };
  });
  let input = $state<HTMLInputElement>();
  /** What someone is typing, until they leave the field. */
  let typed = $state<string>();
  let open = $state<"field" | "list">();

  /** Takes what someone typed, or goes back to what was there if that's no time. */
  function take() {
    if (typed !== undefined) value = timeFrom(typed) ?? value;
    typed = undefined;
  }
</script>

<div>
  <label class="mb-1 block text-[0.85rem] text-gray-300" for={id}>{label}</label>
  <div class="field flex h-9 items-center">
    <input
      {id}
      bind:this={input}
      role="combobox"
      aria-haspopup="listbox"
      aria-expanded={!!open}
      aria-controls="{id}-list"
      class="h-full w-full min-w-0 bg-transparent px-2.5 text-[0.95rem]"
      placeholder={clockOf("20:00")}
      autocomplete="off"
      spellcheck="false"
      value={typed ?? (value && clockOf(value))}
      oninput={(e) => {
        open = undefined;
        typed = e.currentTarget.value;
      }}
      onblur={take}
      onclick={() => (open = justClosed() ? undefined : "field")}
      onkeydown={(e) => {
        const list = e.key === "ArrowDown" || e.key === "ArrowUp";
        if (list) open = "list";
        // Enter also saves, but not without a time that nobody could read.
        if (list || (e.key === "Enter" && typed && !timeFrom(typed))) e.preventDefault();
        else if (e.key === "Enter") take();
      }}
    />
    {#if value}
      <IconButton icon="x" label="Clear" size="sm" class="mr-1.5" onclick={() => (value = "")} />
    {:else}
      <Icon name="clock" class="mr-2.5 text-gray-400" />
    {/if}
  </div>
</div>

{#if open && input}
  {#key open}
    <Options
      id="{id}-list"
      anchor={input}
      {label}
      {options}
      {value}
      near={options.findLast((o) => o.value <= (value || "20:00"))?.value}
      focus={open === "list"}
      onpick={(time) => {
        typed = undefined;
        value = time;
      }}
      onclose={() => (open = undefined)}
    />
  {/key}
{/if}
