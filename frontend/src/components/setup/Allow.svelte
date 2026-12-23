<script lang="ts">
  import type { IconName } from "../../lib/icons";
  import Button from "../ui/Button.svelte";
  import Icon from "../ui/Icon.svelte";

  /** One thing that Sept may use, with what it's for, or how it went. */
  type Props = {
    icon: IconName;
    label: string;
    hint: string;
    state: "new" | "asking" | "yes" | "no" | "missing" | "stuck";
    onask: () => void;
  };
  let { icon, label, hint, state, onask }: Props = $props();
</script>

<li class="flex min-h-13 items-center gap-3 py-2 short:min-h-0 short:py-1">
  <Icon name={icon} size="1.15rem" class={state === "yes" ? "text-white" : "text-gray-400"} />
  <span class="min-w-0 flex-1 text-left" aria-live="polite">
    <span class="block text-[0.92rem]">{label}</span>
    <span class="block text-[0.8rem] text-gray-400">{hint}</span>
  </span>
  {#if state === "yes"}
    <span class="flex h-8 items-center gap-1.5 text-[0.85rem] text-ok">
      <Icon name="check" />Allowed
    </span>
  {:else}
    <Button
      look="glass"
      disabled={state === "asking"}
      aria-label="{state === 'new' || state === 'asking' ? 'Allow' : 'Try again:'} {label}"
      onclick={onask}
    >
      {state === "new" || state === "asking" ? "Allow" : "Try again"}
    </Button>
  {/if}
</li>
