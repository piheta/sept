<script lang="ts">
  import Button from "../ui/Button.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Modal from "../ui/Modal.svelte";

  type Props = { url: string; name: string; onsave: () => void; onclose: () => void };
  let { url, name, onsave, onclose }: Props = $props();
</script>

<Modal title={name} size="bare" {onclose}>
  <img
    src={url}
    alt={name}
    class="mx-auto block max-h-[calc(100vh-5rem)] max-w-[calc(100vw-2rem)] object-contain"
  />
  <div class="flex items-center gap-1 p-1.5">
    <span class="mr-auto truncate pl-1.5 text-[0.86rem] text-gray-300">{name}</span>
    <Button small icon="download" onclick={onsave}>Save</Button>
    <IconButton icon="x" label="Close" size="sm" onclick={onclose} />
  </div>
</Modal>
