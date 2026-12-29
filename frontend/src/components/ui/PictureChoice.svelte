<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { shrink } from "../../lib/picture";
  import Button from "./Button.svelte";

  type Props = {
    label: string;
    /** What it is in a sentence, such as "your picture". */
    what: string;
    size: { width: number; height: number };
    /** Whether there is one, which can be removed. */
    shown: boolean;
    /** Null removes it. A GIF comes along with a still picture of it. */
    onpick: (picture: Blob | null, gif?: File) => Promise<void>;
  };
  let { label, what, size, shown, onpick }: Props = $props();

  async function choose(input: HTMLInputElement) {
    const file = input.files?.[0];
    input.value = ""; // so that the same file can be chosen again
    if (!file) return;
    const gif = file.type === "image/gif" ? file : undefined;
    await app.attempt(`Couldn't change ${what}`, async () => onpick(await shrink(file, size), gif));
  }
</script>

<div>
  <h2 class="mb-1 text-[0.85rem] text-gray-300">{label}</h2>
  <label
    class="inline-flex h-8 cursor-pointer items-center rounded-md bg-white/12 px-3.5 text-[0.9rem] shadow-[var(--edge)] transition-colors hover:bg-white/18 has-focus-visible:outline-2 has-focus-visible:outline-accent/85"
  >
    Choose
    <input
      type="file"
      accept="image/*"
      class="sr-only"
      aria-label="Choose {what}"
      onchange={(e) => choose(e.currentTarget)}
    />
  </label>
  {#if shown}
    <Button
      aria-label="Remove {what}"
      onclick={() => app.attempt(`Couldn't remove ${what}`, () => onpick(null))}
    >
      Remove
    </Button>
  {/if}
</div>
