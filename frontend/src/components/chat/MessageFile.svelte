<script lang="ts">
  import { AUTO_LOAD, fit, kindOf, sizeLabel } from "../../lib/files";
  import { reason } from "../../lib/reason";
  import { backend } from "../../lib/services";
  import type { SharedFile } from "../../lib/types";
  import Icon from "../ui/Icon.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import PictureViewer from "./PictureViewer.svelte";

  type Props = {
    server: string;
    message: string;
    index: number;
    file: SharedFile;
    onsave: () => void;
  };
  let { server, message, index, file, onsave }: Props = $props();

  let url = $state("");
  let loading = $state(false);
  let done = $state(0);
  let problem = $state("");
  /** The web view turned out not to know this format. */
  let unplayable = $state(false);
  let viewing = $state(false);
  let wantsPlay = $state(false);
  /** Someone clicked on it. */
  let wanted = false;

  const kind = $derived(unplayable ? "file" : kindOf(file));
  const visual = $derived(kind === "image" || kind === "video");
  const box = $derived(fit(file.width, file.height, 420, 320));
  const percent = $derived(Math.floor((100 * done) / file.size));

  async function load() {
    if (loading || url) return;
    loading = true;
    problem = "";
    done = 0;
    const stop = backend.on("file", (e) => e.id === file.id && (done = e.done));
    try {
      const loaded = await backend.fetchFile(server, message, index, file, wanted);
      if (gone) URL.revokeObjectURL(loaded);
      else url = loaded;
    } catch (err) {
      problem = reason(err);
    } finally {
      loading = false;
      stop();
    }
  }

  let gone = false;
  $effect(() => () => {
    gone = true;
    URL.revokeObjectURL(url);
  });

  /** Loads small pictures and videos once they are in view, or nearly. */
  function whenVisible(node: HTMLElement) {
    if (!visual || file.size > AUTO_LOAD) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting) return;
        observer.disconnect();
        void load();
      },
      // The margin only counts for the element that scrolls.
      { root: node.closest("[role=log]"), rootMargin: "400px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }

  function play() {
    wantsPlay = true;
    wanted = true;
    void load();
  }
</script>

{#if visual}
  <figure
    class="group/file relative max-w-full overflow-hidden rounded-md bg-black/25"
    style:width="{Math.max(box.width, 120)}px"
    style:aspect-ratio="{Math.max(box.width, 120)} / {Math.max(box.height, 60)}"
    {@attach whenVisible}
  >
    {#if url && kind === "image"}
      <button
        type="button"
        class="flex size-full items-center justify-center"
        aria-label="Open {file.name}"
        onclick={() => (viewing = true)}
      >
        <img
          src={url}
          alt={file.name}
          class="size-full animate-appear object-contain"
          onerror={() => (unplayable = true)}
        />
      </button>
    {:else if url}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video
        src="{url}#t=0.001"
        class="size-full"
        controls
        playsinline
        preload="metadata"
        autoplay={wantsPlay}
        aria-label={file.name}
        onerror={() => (unplayable = true)}
      ></video>
    {:else}
      <button
        type="button"
        class="flex size-full flex-col items-center justify-center gap-1 p-2 text-center text-[0.82rem] text-gray-300 hover:bg-white/5"
        disabled={loading}
        onclick={play}
      >
        {#if loading}
          <span class="tabular-nums" role="status">{percent}%</span>
        {:else if problem}
          <span class="text-rose-200">{problem}</span>
          <span class="text-gray-400">Try again</span>
        {:else}
          <Icon name={kind === "video" ? "play" : "eye"} size="1.5rem" />
          <span class="max-w-full truncate">{file.name}</span>
          <span class="text-gray-400">{sizeLabel(file.size)}</span>
        {/if}
      </button>
    {/if}
    <span
      class="absolute top-1.5 right-1.5 rounded-md bg-black/60 opacity-0 transition-opacity group-focus-within/file:opacity-100 group-hover/file:opacity-100"
    >
      <IconButton icon="download" label="Save {file.name}" size="sm" onclick={onsave} />
    </span>
  </figure>
{:else}
  <div class="card w-80 max-w-full bg-field p-2 text-[0.88rem]">
    <div class="flex items-center gap-2.5">
      <Icon name="file" size="1.5rem" class="ml-0.5 text-gray-400" />
      <div class="min-w-0 flex-1 leading-snug">
        <p class="truncate" title={file.name}>{file.name}</p>
        <p class="text-[0.76rem] text-gray-400">
          {#if loading}{percent}% of{/if}
          {sizeLabel(file.size)}
          {#if unplayable}<span class="text-amber-200">Can't be shown here</span>{/if}
        </p>
      </div>
      {#if kind === "audio" && !url}
        <IconButton
          icon="play"
          label="Play {file.name}"
          size="sm"
          disabled={loading}
          onclick={play}
        />
      {/if}
      <IconButton icon="download" label="Save {file.name}" size="sm" onclick={onsave} />
    </div>
    {#if kind === "audio" && url}
      <audio
        src={url}
        class="mt-2 h-9 w-full"
        controls
        autoplay={wantsPlay}
        onerror={() => (unplayable = true)}
      ></audio>
    {/if}
    {#if problem}<p class="mt-1 text-[0.8rem] text-rose-200" role="alert">{problem}</p>{/if}
  </div>
{/if}

{#if viewing}
  <PictureViewer {url} name={file.name} {onsave} onclose={() => (viewing = false)} />
{/if}
