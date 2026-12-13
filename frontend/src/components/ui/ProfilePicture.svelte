<script lang="ts">
  import { untrack } from "svelte";
  import { app } from "../../lib/app.svelte";
  import { gifs, loadGif } from "../../lib/gifs.svelte";
  import { backend } from "../../lib/services";

  /** A picture or background from a profile, which moves as soon as it can. */
  let { id }: { id: string } = $props();

  const [still, gif] = $derived(id.split("."));

  $effect(() => {
    void app.snapshot; // the person who has the GIF may have come online
    if (gif) untrack(() => void loadGif(gif));
  });
</script>

<img src={gifs[gif] ?? backend.pictureUrl(still)} alt="" class="size-full object-cover" />
