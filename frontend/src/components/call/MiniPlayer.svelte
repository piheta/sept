<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { popouts } from "../../lib/popouts.svelte";
  import { call } from "../../lib/services";
  import IconButton from "../ui/IconButton.svelte";
  import ScreenTile from "./ScreenTile.svelte";

  let hidden = $state("");
  const screens = $derived(
    app.callPeople.flatMap((p) =>
      p.shares.filter((s) => s.kind === "screen").map((s) => ({ id: s.id, owner: p.key })),
    ),
  );
  const { id, owner } = $derived(
    screens.find(
      (s) => call.watching.includes(s.id) && call.streams[s.id] && !popouts.has(s.id),
    ) ?? {
      id: "",
      owner: "",
    },
  );
</script>

{#if id && owner && hidden !== id}
  <div
    class="absolute top-16 right-2 z-10 aspect-video w-56 max-w-[45%] animate-appear rounded-lg shadow-[var(--float)] ring-1 ring-white/10 short:hidden"
  >
    <ScreenTile {id} {owner} small onpick={() => app.open(call.server, call.channel)} />
    <IconButton
      icon="x"
      label="Hide preview"
      size="sm"
      class="absolute top-1 right-1 bg-black/60"
      onclick={() => (hidden = id)}
    />
  </div>
{/if}
