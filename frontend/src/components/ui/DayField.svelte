<script lang="ts">
  import { justClosed } from "../../lib/overlay.svelte";
  import { shortDayOf } from "../../lib/time";
  import Calendar from "./Calendar.svelte";
  import Icon from "./Icon.svelte";
  import IconButton from "./IconButton.svelte";
  import Popover from "./Popover.svelte";

  /** A field for a day, as 2027-01-16, with a calendar to pick it from. */
  type Props = {
    label: string;
    value: string;
    /** The first day that can be picked. */
    min?: string;
    /** What it says without a day. */
    empty: string;
    optional?: boolean;
  };
  let { label, value = $bindable(), min = "", empty, optional = false }: Props = $props();

  const id = $props.id();
  let button = $state<HTMLElement>();
  let open = $state(false);
  /** Whether someone opened it from the keyboard. */
  let keys = $state(false);
</script>

<div>
  <label class="mb-1 block text-[0.85rem] text-gray-300" for={id}>{label}</label>
  <div class="field flex h-9 items-center">
    <button
      {id}
      type="button"
      aria-haspopup="dialog"
      aria-expanded={open}
      aria-describedby="{id}-day"
      class="flex h-full min-w-0 flex-1 items-center gap-2 px-2.5 text-left text-[0.95rem] outline-none"
      bind:this={button}
      onclick={(e) => {
        keys = e.currentTarget.matches(":focus-visible");
        open = !justClosed();
      }}
    >
      <span id="{id}-day" class="truncate {value ? '' : 'text-gray-400'}">
        {value ? shortDayOf(value) : empty}
      </span>
      {#if !optional || !value}<Icon name="calendar" class="ml-auto text-gray-400" />{/if}
    </button>
    {#if optional && value}
      <IconButton icon="x" label="Clear" size="sm" class="mr-1.5" onclick={() => (value = "")} />
    {/if}
  </div>
</div>

{#if open && button}
  <Popover anchor={button} {label} onclose={() => (open = false)}>
    <Calendar
      {value}
      {min}
      {keys}
      onpick={(day) => {
        value = day;
        button?.focus();
        open = false;
      }}
    />
  </Popover>
{/if}
