<script lang="ts">
  import { call } from "../../lib/services";

  let { id }: { id: string } = $props();
  const percent = $derived(Math.round(call.volume(id) * 100));
</script>

<!-- The whole row shows the focus, like the other items of a menu. -->
<label class="block rounded-md px-2 py-1.5 text-[0.85rem] text-gray-300 has-focus-visible:bg-lift">
  <span class="flex justify-between">Volume <span class="tabular-nums">{percent}%</span></span>
  <input
    type="range"
    min="0"
    max="200"
    step="5"
    value={percent}
    oninput={(e) => call.setVolume(id, e.currentTarget.valueAsNumber / 100)}
    ondblclick={() => call.setVolume(id, 1)}
    class="mt-1 w-full accent-gray-200 outline-none"
  />
</label>
