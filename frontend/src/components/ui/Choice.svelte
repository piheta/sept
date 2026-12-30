<script lang="ts">
  import { justClosed } from "../../lib/overlay.svelte";
  import Icon from "./Icon.svelte";
  import Options, { type Option } from "./Options.svelte";

  /** A field to choose one of a few things. The system's own looks different everywhere. */
  type Props = {
    label: string;
    options: Option[];
    value: string;
    onpick: (value: string) => void;
  };
  let { label, options, value, onpick }: Props = $props();

  const id = $props.id();
  let button = $state<HTMLElement>();
  let open = $state(false);
</script>

<div>
  <label class="mb-1 block text-[0.85rem] text-gray-300" for={id}>{label}</label>
  <button
    {id}
    type="button"
    role="combobox"
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-controls="{id}-list"
    class="field flex h-9 w-full items-center gap-2 px-2.5 text-left text-[0.95rem] outline-none"
    bind:this={button}
    onclick={() => (open = !justClosed())}
    onkeydown={(e) => {
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      e.preventDefault();
      open = true;
    }}
  >
    <span class="truncate">{options.find((o) => o.value === value)?.label ?? ""}</span>
    <Icon name="chevron-down" class="ml-auto text-gray-400" />
  </button>
</div>

{#if open && button}
  <Options
    id="{id}-list"
    anchor={button}
    {label}
    {options}
    {value}
    {onpick}
    onclose={() => (open = false)}
  />
{/if}
