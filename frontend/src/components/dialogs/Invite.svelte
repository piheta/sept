<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { copyText } from "../../lib/platform";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";

  let { server, onclose }: { server: string; onclose: () => void } = $props();

  let copied = $state(false);
  const name = $derived(app.servers.find((s) => s.id === server)?.name ?? "");
  let invite = $derived(backend.invite(server, false));

  async function copyInvite(link: string) {
    copied = await app.attempt("Couldn't copy the invite", () => copyText(link));
    setTimeout(() => (copied = false), 2000);
  }

  async function stopEarlier() {
    const next = backend.invite(server, true);
    if (await app.attempt("Couldn't stop them", () => next)) {
      invite = next;
      app.toast(
        "info",
        "Earlier invites stopped",
        "Those you made on this device don't work any more.",
      );
    }
  }
</script>

<Modal title="Invite people to {name}" {onclose}>
  {#await invite}
    <p class="text-gray-400">Loading</p>
  {:then { link, others }}
    <p
      class="selectable rounded-md bg-field p-2.5 font-mono text-[0.78rem] break-all text-gray-200"
    >
      {link}
    </p>
    <p class="mt-2.5 text-[0.84rem] text-balance text-gray-400">
      Send this privately. Anyone who has it can join within a week.
    </p>
    <div class="mt-4 flex flex-wrap justify-end gap-2">
      {#if others}<Button onclick={stopEarlier}>Stop earlier invites</Button>{/if}
      <Button look="main" icon={copied ? "check" : "copy"} onclick={() => copyInvite(link)}>
        {copied ? "Copied" : "Copy invite"}
      </Button>
    </div>
  {:catch err}
    <p class="text-bad" role="alert">{reason(err)}</p>
  {/await}
</Modal>
