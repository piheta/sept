<script lang="ts">
  import { autofocus } from "../lib/focus";
  import { reason } from "../lib/reason";
  import { backend } from "../lib/services";
  import Icon from "./ui/Icon.svelte";

  let name = $state("");
  let busy = $state(false);
  let error = $state("");

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!name.trim() || busy) return;
    busy = true;
    error = "";
    try {
      await backend.setName(name.trim());
    } catch (err) {
      error = reason(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="drag absolute inset-x-0 top-0 h-20"></div>
<main class="flex h-full items-center justify-center p-4">
  <pre
    class="translate-y-[0.35rem] pr-6 font-mono text-2xl leading-6 font-bold text-gray-900"
    role="img"
    aria-label="Sept">
╔═╗╔═╗╔═╗╔╦╗
╚═╗╠═ ╠═╝ ║
╠═╝╚═╝╩   ╩
</pre>

  <form class="relative flex w-56 flex-col" onsubmit={submit}>
    <label>
      Your name
      <span class="relative mt-2 mb-2 flex h-8">
        <Icon name="user" class="absolute top-2 left-2 text-gray-500" />
        <input
          class="w-full rounded-md bg-gray-900 pl-8 placeholder:text-gray-500"
          placeholder="Name"
          maxlength="32"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          bind:value={name}
          {@attach autofocus}
        />
      </span>
    </label>
    {#if error}<p class="text-[0.9rem] text-bad" role="alert">{error}</p>{/if}
    <button
      type="submit"
      class="no-drag mt-2 h-8 rounded-md bg-white text-gray-900 transition-colors hover:bg-gray-200"
      disabled={busy}
    >
      Continue
    </button>
    <p class="mt-2 text-[0.8rem] text-gray-400">
      No account needed. Your identity is a key kept on this device.
    </p>
  </form>
</main>
