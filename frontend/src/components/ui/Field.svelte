<script lang="ts">
  import type { HTMLInputAttributes } from "svelte/elements";
  import { autofocus } from "../../lib/focus";
  import type { IconName } from "../../lib/icons";
  import Icon from "./Icon.svelte";

  type Props = Omit<HTMLInputAttributes, "value"> & {
    value: string;
    label: string;
    icon?: IconName;
    hint?: string;
    focus?: boolean;
  };
  let { value = $bindable(), label, icon, hint = "", focus = false, ...rest }: Props = $props();
</script>

<label class="block">
  <span class="mb-1 block text-[0.85rem] text-gray-300">{label}</span>
  <span class="field flex h-9 items-center">
    {#if icon}<Icon name={icon} class="ml-2.5 text-gray-400" />{/if}
    <!-- WebKit shows today in an empty field for a day, as if someone had picked it. -->
    <input
      class="h-full w-full min-w-0 bg-transparent px-2.5 text-[0.95rem] {value
        ? ''
        : 'not-focus:[&::-webkit-datetime-edit]:opacity-0'}"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      bind:value
      {@attach (node) => {
        if (focus) autofocus(node);
      }}
      {...rest}
    />
  </span>
  {#if hint}<span class="mt-1 block text-[0.8rem] text-gray-400">{hint}</span>{/if}
</label>
