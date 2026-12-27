<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { autofocus } from "../../lib/focus";
  import { shrink, sizes } from "../../lib/picture";
  import { reason } from "../../lib/reason";
  import Button from "../ui/Button.svelte";
  import type { Scene } from "./scene";
  import type { Picture } from "./Setup.svelte";

  /** The step for a name, and a picture that the scene shows in its bubble. */
  type Props = {
    scene: Scene;
    name: string;
    picture: Picture | null;
    onback: () => void;
    onnext: () => void;
  };
  let { scene, name = $bindable(), picture = $bindable(), onback, onnext }: Props = $props();

  let error = $state("");

  async function choose(input: HTMLInputElement) {
    const file = input.files?.[0];
    input.value = ""; // so that the same file can be chosen again
    if (!file) return;
    error = "";
    try {
      const still = await shrink(file, sizes.picture);
      scene.paint(await createImageBitmap(still));
      picture = { still, gif: file.type === "image/gif" ? file : undefined };
    } catch (err) {
      error = reason(err);
    }
  }
</script>

<div class="flex h-full items-center justify-center p-4">
  <form
    class="flex w-80 flex-col items-center"
    onsubmit={(e) => {
      e.preventDefault();
      if (name.trim()) onnext();
    }}
  >
    <label
      class="group mb-5 flex cursor-pointer flex-col items-center gap-2 rounded-lg p-1 text-[0.85rem] text-gray-300 hover:text-white has-focus-visible:outline-2 has-focus-visible:outline-accent/85 short:mb-1.5 short:gap-1"
    >
      <span class="h-34 w-36 short:h-17 short:w-18" {@attach scene.holder}></span>
      {picture ? "Choose another picture" : "Choose a picture"}
      <input
        type="file"
        accept="image/*"
        class="sr-only"
        onchange={(e) => void choose(e.currentTarget)}
      />
    </label>
    <h1 class="text-[1.3rem] font-semibold tracking-[-0.01em] text-balance short:text-[1.05rem]">
      What do your friends call you?
    </h1>
    <label class="field mt-3 block w-64 short:mt-1.5">
      <span class="sr-only">Your name</span>
      <input
        class="h-9 w-full bg-transparent px-3 text-center"
        placeholder="Name"
        maxlength="32"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        bind:value={name}
        {@attach autofocus}
      />
    </label>
    {#if error}<p class="mt-2 text-[0.9rem] text-bad" role="alert">{error}</p>{/if}
    <div class="mt-4 flex gap-2 short:mt-2">
      <Button onclick={onback}>Back</Button>
      <Button type="submit" look="main" disabled={!name.trim()}>Continue</Button>
    </div>
    <Button
      class="mt-5 text-gray-300 short:mt-1"
      small
      onclick={() => (app.dialog = { kind: "add-device" })}
    >
      I already use Sept
    </Button>
  </form>
</div>
