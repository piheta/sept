<script lang="ts">
  import type { Snippet } from "svelte";
  import { noteClosed, type Anchor } from "../../lib/overlay.svelte";

  type Props = {
    anchor: Anchor;
    side?: "top" | "bottom" | "right";
    align?: "start" | "end";
    id?: string;
    label: string;
    role?: "dialog" | "menu" | "listbox";
    /** "manual" keeps it open until the parent removes it. */
    mode?: "auto" | "manual";
    /** Without it, only the parent closes it. */
    onclose?: () => void;
    class?: string;
    children: Snippet;
  };
  let {
    anchor,
    side = "bottom",
    align = "start",
    id,
    label,
    role = "dialog",
    mode = "auto",
    onclose,
    class: className = "",
    children,
  }: Props = $props();

  const GAP = 6;
  const EDGE = 8;

  function place(node: HTMLElement) {
    const box =
      anchor instanceof Element
        ? anchor.getBoundingClientRect()
        : new DOMRect(anchor.x, anchor.y, 0, 0);
    const { offsetWidth: w, offsetHeight: h } = node;
    let x = align === "start" ? box.left : box.right - w;
    let y = side === "top" ? box.top - h - GAP : box.bottom + GAP;
    if (side === "right") {
      x = box.right + GAP;
      y = box.top;
    } else if (side === "bottom" && y + h > innerHeight - EDGE && box.top - h - GAP > EDGE) {
      y = box.top - h - GAP;
    } else if (side === "top" && y < EDGE && box.bottom + GAP + h < innerHeight - EDGE) {
      y = box.bottom + GAP;
    }
    node.style.left = `${Math.max(EDGE, Math.min(x, innerWidth - w - EDGE))}px`;
    node.style.top = `${Math.max(EDGE, Math.min(y, innerHeight - h - EDGE))}px`;
  }

  function open(node: HTMLElement) {
    node.showPopover();
    place(node);
    const observer = new ResizeObserver(() => place(node));
    observer.observe(node);
    const onresize = () => place(node);
    addEventListener("resize", onresize);
    return () => {
      observer.disconnect();
      removeEventListener("resize", onresize);
    };
  }
</script>

<div
  {id}
  popover={mode}
  {role}
  aria-label={label}
  class="fixed inset-auto m-0 max-h-[calc(100vh-1rem)] max-w-[calc(100vw-1rem)] floating animate-appear overflow-hidden rounded-lg text-white {className}"
  {@attach open}
  onbeforetoggle={(e) => e.newState === "closed" && noteClosed()}
  ontoggle={(e) => e.newState === "closed" && onclose?.()}
>
  {@render children()}
</div>
