<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { desktop } from "../../lib/desktop.svelte";
  import { autofocus } from "../../lib/focus";
  import { isMac } from "../../lib/platform";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Field from "../ui/Field.svelte";
  import Modal from "../ui/Modal.svelte";

  /**
   * One of someone's devices shows a code, and they enter it on the new one. Then each asks
   * whether the other is right. Without any device left, they enter their words instead.
   */
  let { onclose }: { onclose: () => void } = $props();

  /** Whether this is the new one, where nobody has a name yet. */
  const fresh = !app.me;
  /** Also what they entered, which may be their words. */
  let code = $state("");
  const words = $derived(code.trim().split(/[\s,;]+/).length > 2);
  let name = $state("");
  /** What the other device is called, or on the new one, who it belongs to. */
  let other = $state("");
  /** When we heard of it. A click right after that is meant for what was there before. */
  let heard = 0;
  let busy = $state(false);
  let error = $state("");
  const title = $derived.by(() => {
    if (!other) return fresh ? "Add this device" : "Add a device";
    if (!fresh) return `Add ${other} to your devices?`;
    return busy ? "Almost done" : `Become ${other} on this device?`;
  });

  /** Does something that the other device answers, so it's over once we hear of that. */
  async function ask(action: () => Promise<unknown>) {
    busy = true;
    error = "";
    try {
      await action();
    } catch (err) {
      over(reason(err));
    }
  }

  function over(why = "") {
    busy = false;
    error = why;
    if (why && !fresh) code = ""; // it doesn't work any more
  }

  $effect(() => {
    const off = backend.on("link", ({ asks, done, reason: why }) => {
      if (done) return onclose();
      other = asks;
      heard = performance.now();
      over(why && reason(why));
    });
    if (!fresh) void offer();
    return () => {
      off();
      void backend.cancelLink();
    };
  });

  function offer() {
    code = "";
    return ask(async () => {
      code = await backend.offerLink();
      over();
    });
  }

  function agree() {
    if (performance.now() - heard < 500) return;
    void ask(backend.acceptLink);
  }

  function enter() {
    if (busy || !code.trim() || (words && !name.trim())) return;
    if (isMac) desktop.settle(); // as with someone who is new
    void ask(async () => {
      if (!words) return backend.linkTo(code);
      await backend.setUp(name.trim(), code, true);
      onclose();
      app.toast("info", "Welcome back", "Ask your friends for new invites.");
    });
  }
</script>

<Modal {title} {onclose}>
  {#if other}
    <p class="text-[0.92rem] text-gray-300" aria-live="polite">
      {#if !fresh}
        It will be you in all servers and chats, and can remove your other devices. Only add it if
        it's in front of you.
      {:else if busy}
        Now click <strong>Add</strong> on your other device.
      {:else}
        Only go on if you are {other}. Otherwise someone else sees everything you do here.
      {/if}
    </p>
  {:else if fresh}
    <form
      id="code"
      onsubmit={(e) => {
        e.preventDefault();
        enter();
      }}
    >
      <label class="block">
        <span class="mb-1 block text-[0.85rem] text-gray-300">Code, or your 12 words</span>
        <span class="field block">
          <textarea
            bind:value={code}
            rows="3"
            class="scroll-thin block w-full resize-none bg-transparent px-2.5 py-1.5 text-[0.95rem]"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            onkeydown={(e) => {
              if (e.key !== "Enter" || words) return;
              e.preventDefault();
              enter();
            }}
            {@attach autofocus}></textarea>
        </span>
      </label>
      {#if words}
        <div class="mt-3">
          <Field
            label="Name"
            bind:value={name}
            maxlength={32}
            hint="If friends see someone new, a word was wrong."
          />
        </div>
      {:else}
        <p class="mt-1 text-[0.8rem] text-gray-400">
          Get a code on your other device: Settings, Profile.
        </p>
      {/if}
    </form>
  {:else if code}
    {const [letters, node] = $derived(code.split("@"))}
    <p class="selectable rounded-md bg-field p-2.5 text-center font-mono break-all">
      <span class="text-[1.5rem]">{letters}</span>
      {#if node}<span class="block text-[0.85rem] text-gray-300">@{node}</span>{/if}
    </p>
    <p class="mt-2.5 text-[0.92rem] text-gray-300">
      Enter this on the other device, under <strong>I already use Sept</strong>. It works for ten
      minutes.
    </p>
    <p class="mt-2 text-[0.84rem] text-gray-400">
      Never give it to anyone else. Whoever has it can ask to be you.
    </p>
  {:else if busy}
    <p class="text-gray-400">Loading</p>
  {/if}
  {#if error}<p class="mt-2 text-[0.88rem] text-bad" role="alert">{error}</p>{/if}
  <div class="mt-4 flex justify-end gap-2">
    <Button onclick={onclose}>{other && !fresh ? "Don't add" : "Cancel"}</Button>
    {#if other}
      <Button look="main" disabled={busy} onclick={agree}>{fresh ? "Continue" : "Add"}</Button>
    {:else if fresh}
      <Button
        type="submit"
        form="code"
        look="main"
        disabled={busy || !code.trim() || (words && !name.trim())}
      >
        {busy ? "Connecting" : "Continue"}
      </Button>
    {:else if error}
      <Button look="main" onclick={offer}>New code</Button>
    {/if}
  </div>
</Modal>
