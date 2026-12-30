<script lang="ts">
  import { autofocus } from "../../lib/focus";
  import { copyPicture } from "../../lib/menus";
  import { overlay } from "../../lib/overlay.svelte";
  import { isWindows } from "../../lib/platform";
  import { wheeled, whole, Zoom } from "../../lib/zoom";
  import Button from "../ui/Button.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Modal from "../ui/Modal.svelte";

  type Props = { url: string; name: string; onsave: () => void; onclose: () => void };
  let { url, name, onsave, onclose }: Props = $props();

  /** What the window keeps free around the picture, for the rows below and above it and a margin. */
  const AROUND = { width: 32, height: isWindows ? 112 : 80 };

  let innerWidth = $state(0);
  let innerHeight = $state(0);
  let naturalWidth = $state(0);
  let naturalHeight = $state(0);
  let frame = $state<HTMLElement>();
  let wanted = $state.raw(whole);

  const zoom = $derived(
    new Zoom(
      { width: naturalWidth, height: naturalHeight },
      { width: innerWidth - AROUND.width, height: innerHeight - AROUND.height },
    ),
  );
  /** Fits again after the window became larger or smaller. */
  const view = $derived(zoom.keep(wanted));
  const size = $derived(zoom.size(view));
  const box = $derived(zoom.frame(view));

  /** Where a pointer is, from the middle of the picture's frame. */
  function at({ clientX, clientY }: { clientX: number; clientY: number }) {
    const { left, top, width, height } = frame!.getBoundingClientRect();
    return { x: clientX - left - width / 2, y: clientY - top - height / 2 };
  }

  /** The scale when a pinch began, or 0. */
  let pinched = 0;

  function onwheel(e: WheelEvent) {
    if (overlay.menu) return;
    e.preventDefault();
    if (!pinched) wanted = zoom.to(view, view.scale * wheeled(e), at(e));
  }

  /** WebKit on a Mac has events of its own for a pinch. Elsewhere it turns the wheel. */
  function ongesture(e: Event) {
    e.preventDefault();
    const { type, scale, clientX, clientY } = e as Event &
      Record<"scale" | "clientX" | "clientY", number>;
    if (type === "gesturestart") pinched = view.scale;
    else if (pinched) wanted = zoom.to(view, pinched * scale, at({ clientX, clientY }));
    if (type === "gestureend") pinched = 0;
  }

  // On the whole dialog, as the picture can shrink away from under the pointer.
  function listen(node: HTMLElement) {
    const dialog = node.closest("dialog")!;
    const gestures = ["gesturestart", "gesturechange", "gestureend"];
    dialog.addEventListener("wheel", onwheel, { passive: false });
    for (const type of gestures) dialog.addEventListener(type, ongesture);
    return () => {
      dialog.removeEventListener("wheel", onwheel);
      for (const type of gestures) dialog.removeEventListener(type, ongesture);
    };
  }

  let presses = 0;
  /** Where the pointer that drags the picture was last. */
  let held: { x: number; y: number } | null = null;

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    presses++;
    if (e.button || e.ctrlKey || view.scale === 1) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    held = { x: e.clientX, y: e.clientY };
  }

  function onpointermove(e: PointerEvent) {
    if (!held) return;
    wanted = zoom.move(view, e.clientX - held.x, e.clientY - held.y);
    held = { x: e.clientX, y: e.clientY };
  }

  function ondblclick(e: MouseEvent) {
    // The first click of the two may have been the one that opened the picture.
    if (presses > 1) wanted = zoom.toggle(view, at(e));
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "+" || e.key === "=") wanted = zoom.to(view, view.scale * 1.5);
    else if (e.key === "-") wanted = zoom.to(view, view.scale / 1.5);
    else if (e.key === "0") wanted = whole;
    else return;
    e.preventDefault();
  }
</script>

<svelte:window bind:innerWidth bind:innerHeight {onkeydown} />

<Modal title={name} size="bare" {onclose}>
  <!-- It has the focus itself, or the first button would light up. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    bind:this={frame}
    tabindex="-1"
    class="relative mx-auto touch-pinch-zoom overflow-hidden outline-none {view.scale > 1
      ? 'cursor-grab active:cursor-grabbing'
      : ''}"
    style:width="{box.width}px"
    style:height="{box.height}px"
    {onpointerdown}
    {onpointermove}
    onlostpointercapture={() => (held = null)}
    {ondblclick}
    {@attach listen}
    {@attach autofocus}
  >
    <img
      src={url}
      alt={name}
      bind:naturalWidth
      bind:naturalHeight
      class="absolute max-w-none"
      style:width="{size.width}px"
      style:height="{size.height}px"
      style:left="{(box.width - size.width) / 2 + view.x}px"
      style:top="{(box.height - size.height) / 2 + view.y}px"
    />
  </div>
  <div class="flex items-center gap-1 p-1.5">
    <span class="mr-auto truncate pl-1.5 text-[0.86rem] text-gray-300">{name}</span>
    <Button small icon="copy" onclick={() => copyPicture(url)}>Copy</Button>
    <Button small icon="download" onclick={onsave}>Save</Button>
    <IconButton icon="x" label="Close" size="sm" onclick={onclose} />
  </div>
</Modal>
