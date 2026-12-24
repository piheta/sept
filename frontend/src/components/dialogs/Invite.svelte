<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { reason } from "../../lib/reason";
  import { copyText } from "../../lib/platform";
  import { backend } from "../../lib/services";
  import Button from "../ui/Button.svelte";
  import Modal from "../ui/Modal.svelte";

  /** With whom, it's for someone who was just let back in. That made older invites useless. */
  type Props = { server: string; whom?: string; onclose: () => void };
  let { server, whom, onclose }: Props = $props();

  let copied = $state(false);
  const name = $derived(app.servers.find((s) => s.id === server)?.name ?? "");
  const invite = $derived(backend.invite(server));

  async function copyInvite(text: string) {
    copied = await app.attempt("Couldn't copy the invite", () => copyText(text));
    setTimeout(() => (copied = false), 2000);
  }
</script>

<Modal title="Invite {whom ?? 'people'} to {name}" {onclose}>
  {#await invite}
    <p class="text-gray-400">Loading</p>
  {:then text}
    <p
      class="selectable scroll-thin max-h-28 overflow-y-auto rounded-md bg-field p-2.5 font-mono text-[0.78rem] break-all text-gray-200"
    >
      {text}
    </p>
    <p class="mt-2.5 text-[0.84rem] text-gray-400">
      Send this privately. Anyone who has it can join{whom
        ? ". Invites from before stopped working."
        : ", until the owner resets invites."}
    </p>
    <div class="mt-4 flex justify-end">
      <Button look="main" icon={copied ? "check" : "copy"} onclick={() => copyInvite(text)}>
        {copied ? "Copied" : "Copy invite"}
      </Button>
    </div>
  {:catch err}
    <p class="text-bad" role="alert">{reason(err)}</p>
  {/await}
</Modal>
