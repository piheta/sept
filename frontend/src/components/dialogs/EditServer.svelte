<script lang="ts">
  import { sizes } from "../../lib/picture";
  import { backend } from "../../lib/services";
  import type { Server } from "../../lib/types";
  import AboutForm from "../ui/AboutForm.svelte";
  import Modal from "../ui/Modal.svelte";
  import PictureChoice from "../ui/PictureChoice.svelte";

  let { server, onclose }: { server: Server; onclose: () => void } = $props();

  const pictures = [
    { part: "icon", label: "Icon", size: sizes.picture },
    { part: "background", label: "Background", size: sizes.banner },
  ] as const;
</script>

<Modal title="Edit server" {onclose}>
  <div class="flex flex-wrap gap-x-5 gap-y-3">
    {#each pictures as { part, label, size } (part)}
      <PictureChoice
        {label}
        what="the {part}"
        {size}
        shown={!!server[part]}
        onpick={(...picked) => backend.setServerPicture(server.id, part, ...picked)}
      />
    {/each}
  </div>
  <AboutForm
    saved={server}
    label="Description"
    maxlength={40}
    focus
    onsave={async (name, about) => {
      await backend.editServer(server.id, name, about);
      onclose();
    }}
  />
</Modal>
