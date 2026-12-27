<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { desktop } from "../../lib/desktop.svelte";
  import { autofocus } from "../../lib/focus";
  import { copyText, isMac } from "../../lib/platform";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import type { Scene } from "./scene";
  import type { Picture } from "./Setup.svelte";

  /**
   * The last step: twelve words that show who someone is once they lost all their devices. Sept
   * forgets them here, so it asks for one of them first.
   */
  type Props = {
    scene: Scene;
    heading: (node: HTMLElement) => void;
    name: string;
    picture: Picture | null;
    words: string;
    onback: () => void;
  };
  let {
    scene,
    heading,
    name,
    picture = $bindable(),
    words = $bindable(),
    onback,
  }: Props = $props();

  /** Which word they have to look up, from 1 on, or 0 while they see all of them. */
  let asked = $state(0);
  let answer = $state("");
  /** From then on the app takes over, unless something goes wrong. */
  let busy = $state(false);
  let error = $state("");

  if (!words) {
    backend.newWords().then(
      (made) => (words = made),
      (err) => (error = reason(err)),
    );
  }

  async function copy() {
    if (await app.attempt("Couldn't copy your words", () => copyText(words))) {
      app.toast("info", "Copied", "Paste them somewhere safe.");
    }
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    if (!asked) asked = 1 + Math.floor(Math.random() * 12);
    else if (answer.trim().toLowerCase() === words.split(" ")[asked - 1]) void finish(words);
    else error = `That isn't word ${asked}.`;
  }

  function back() {
    if (!asked) return onback();
    asked = 0;
    answer = error = "";
  }

  async function finish(saved = "") {
    if (busy) return;
    busy = true;
    error = "";
    try {
      if (picture) await use(picture);
      if (isMac) desktop.settle(); // nobody else had a choice to make
      await (saved ? backend.setUp(name.trim(), saved, false) : backend.setName(name.trim()));
    } catch (err) {
      error = reason(err);
      busy = false;
    }
  }

  async function use({ still, gif }: Picture) {
    try {
      await backend.setPicture("picture", still, gif);
    } catch (err) {
      // It won't be taken the next time either, and they should get past this.
      picture = null;
      scene.paint(null);
      throw err;
    }
  }
</script>

<div
  class="scroll-thin flex h-full overflow-y-auto p-4 transition-opacity duration-200 {busy
    ? 'opacity-0'
    : ''}"
>
  <form class="m-auto flex max-w-120 flex-col items-center" onsubmit={submit}>
    <span class="mb-5 h-25 w-27 short:hidden" {@attach scene.holder}></span>
    {#if asked}
      <h1 class="text-[1.3rem] font-semibold tracking-[-0.01em] short:text-[1.05rem]">
        What is word {asked}?
      </h1>
      <p class="mt-1.5 text-balance text-gray-300">Look it up where you saved them.</p>
      <label class="field mt-4 block w-64">
        <span class="sr-only">Word {asked}</span>
        <input
          class="h-9 w-full bg-transparent px-3 text-center"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          bind:value={answer}
          {@attach autofocus}
        />
      </label>
    {:else}
      <h1
        class="text-[1.3rem] font-semibold tracking-[-0.01em] outline-none short:text-[1.05rem]"
        tabindex="-1"
        {@attach heading}
      >
        Save these 12 words
      </h1>
      <p class="mt-1.5 text-balance text-gray-300">
        If you lose all your devices, they show friends it's still you. You only see them once.
      </p>
      <ol class="selectable my-4 grid w-full grid-cols-3 gap-1.5 text-left sm:grid-cols-4">
        {#each words.split(" ") as word, i (i)}
          <li class="flex items-baseline gap-2 rounded-md bg-field px-2.5 py-1.5">
            <span class="w-4 text-right text-[0.78rem] text-gray-400 tabular-nums">{i + 1}</span>
            {word}
          </li>
        {/each}
      </ol>
      <p class="text-[0.84rem] text-balance text-gray-400">
        Keep them on paper, or in a password manager like Bitwarden. Anyone who has them can be you.
      </p>
    {/if}
    {#if error}<p class="mt-2 text-[0.9rem] text-bad" role="alert">{error}</p>{/if}
    <div class="mt-4 flex flex-wrap justify-center gap-2 short:mt-2">
      <Button onclick={back}>Back</Button>
      {#if asked}
        <Button type="submit" look="main" disabled={busy || !answer.trim()}>Continue</Button>
      {:else}
        <Button onclick={() => finish()}>Skip</Button>
        <Button look="glass" icon="copy" disabled={!words} onclick={copy}>Copy</Button>
        <Button type="submit" look="main" disabled={!words}>I saved them</Button>
      {/if}
    </div>
  </form>
</div>
