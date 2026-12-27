<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { desktop } from "../../lib/desktop.svelte";
  import { autofocus } from "../../lib/focus";
  import { shrink, sizes } from "../../lib/picture";
  import { isMac } from "../../lib/platform";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import type { Scene } from "./scene";
  import type { Picture } from "./Setup.svelte";

  /** The last step: a name, and a picture that the scene shows in its bubble. */
  type Props = {
    scene: Scene;
    name: string;
    picture: Picture | null;
    onback: () => void;
  };
  let { scene, name = $bindable(), picture = $bindable(), onback }: Props = $props();

  /** From then on the app takes over, unless something goes wrong. */
  let busy = $state(false);
  let error = $state("");

  /** Keeps the bubble where the form has room for it. */
  const holder = (node: HTMLElement) => {
    const place = () => scene.hold(node.getBoundingClientRect());
    const size = new ResizeObserver(place);
    size.observe(node);
    size.observe(node.closest("form")!); // it moves when an error appears
    addEventListener("resize", place);
    return () => {
      size.disconnect();
      removeEventListener("resize", place);
    };
  };

  async function choose(input: HTMLInputElement) {
    const file = input.files?.[0];
    input.value = ""; // so that the same file can be chosen again
    if (!file) return;
    error = "";
    try {
      const still = await shrink(file, sizes.picture);
      show(await createImageBitmap(still));
      picture = { still, gif: file.type === "image/gif" ? file : undefined };
    } catch (err) {
      error = reason(err);
    }
  }

  function show(image: ImageBitmap | null) {
    scene.picture = image;
    scene.refresh();
  }

  async function use({ still, gif }: Picture) {
    try {
      await backend.setPicture("picture", still, gif);
    } catch (err) {
      // It won't be taken the next time either, and they should get past this.
      picture = null;
      show(null);
      throw err;
    }
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!name.trim() || busy) return;
    busy = true;
    error = "";
    try {
      if (picture) await use(picture);
      if (isMac) desktop.settle(); // nobody else had a choice to make
      await backend.setName(name.trim());
    } catch (err) {
      error = reason(err);
      busy = false;
    }
  }
</script>

<div
  class="flex h-full items-center justify-center p-4 transition-opacity duration-200 {busy
    ? 'opacity-0'
    : ''}"
>
  <form class="flex w-80 flex-col items-center" onsubmit={submit}>
    <label
      class="group mb-5 flex cursor-pointer flex-col items-center gap-2 rounded-lg p-1 text-[0.85rem] text-gray-300 hover:text-white has-focus-visible:outline-2 has-focus-visible:outline-accent/85 short:mb-1.5 short:gap-1"
    >
      <span class="h-34 w-36 short:h-17 short:w-18" {@attach holder}></span>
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
      <Button type="submit" look="main" disabled={busy || !name.trim()}>Continue</Button>
    </div>
    <p class="mt-5 max-w-72 text-[0.84rem] text-pretty text-gray-400 short:hidden">
      Without a picture, you get a landscape drawn from your key. You can change both later.
    </p>
    <Button
      class="mt-3 text-gray-300 short:mt-1"
      small
      onclick={() => (app.dialog = { kind: "add-device" })}
    >
      I already use Sept
    </Button>
  </form>
</div>
