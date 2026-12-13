<script lang="ts">
  type Props = {
    label: string;
    hint?: string;
    checked: boolean;
    onchange: (checked: boolean) => void;
  };
  let { label, hint = "", checked, onchange }: Props = $props();
</script>

<label class="flex items-center justify-between gap-4 py-2">
  <span>
    <span class="block text-[0.92rem]">{label}</span>
    {#if hint}<span class="block text-[0.8rem] text-gray-400">{hint}</span>{/if}
  </span>
  <input
    type="checkbox"
    role="switch"
    {checked}
    onchange={(e) => onchange(e.currentTarget.checked)}
    class="relative h-5 w-9 shrink-0 cursor-pointer appearance-none rounded-full bg-white/15 transition-colors before:absolute before:top-0.5 before:left-0.5 before:size-4 before:rounded-full before:bg-gray-300 before:transition-transform checked:bg-emerald-500 checked:before:translate-x-4 checked:before:bg-white"
  />
</label>
