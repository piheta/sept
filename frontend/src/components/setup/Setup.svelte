<script module lang="ts">
  /** A picture someone chose, and the GIF it stands for if it moves. */
  export type Picture = { still: Blob; gif?: File };
</script>

<script lang="ts">
  import { fade, fly } from "svelte/transition";
  import { app } from "../../lib/app.svelte";
  import { avatarArt } from "../../lib/avatar";
  import { desktop } from "../../lib/desktop.svelte";
  import { isMac } from "../../lib/platform";
  import Button from "../ui/Button.svelte";
  import Allowances from "./Allowances.svelte";
  import { Device } from "./device.svelte";
  import Naming from "./Naming.svelte";
  import { NAME, Scene } from "./scene";
  import Words from "./Words.svelte";

  /** What makes Sept different: what it is, how, and where that ends. */
  const facts = [
    {
      title: "You are a key, not an account",
      text: "No email, phone number or password.",
    },
    {
      title: "Messages are kept on your devices",
      text: "Yours and your friends'. The node in between can't read them.",
      limit: "It does see your IP address, and when you're online.",
    },
    {
      title: "Calls are encrypted twice",
      text: "The node can't hear or see you.",
      limit: "Nobody has audited Sept yet.",
    },
  ];

  /** The step after those: what Sept may use. Only a Mac asks about that. */
  const ALLOW = facts.length + 1;

  const calm = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const mic = new Device("microphone");
  const camera = new Device("camera");

  let scene = $state.raw() as Scene;
  let step = $state(0);
  /** Each visit to a step is a new one, or Svelte brings back what is still leaving. */
  let visit = $state(0);
  /** Which way we went last: 1 on, or -1 back. */
  let way = $state(1);
  /** The beginning is over. */
  let ready = $state(false);
  let windowHeight = $state(innerHeight);
  /** Where the text begins, in pixels from the top. The nearest hill ends up there. */
  let top = $state(0);
  // Kept here, so that they are still there after going back.
  let name = $state("");
  let picture = $state.raw<Picture | null>(null);
  let words = $state("");

  function go(to: number) {
    way = to < step ? -1 : 1;
    step = to === ALLOW && !isMac ? to + way : to;
    visit++;
  }

  /** Also when they come back from the system's settings. Without an answer, it's a no. */
  const refresh = () => void desktop.refresh().catch(() => {});
  $effect(refresh);

  // Here and not in the step, which stays on screen for a moment after someone left.
  $effect(() => {
    if (step !== ALLOW) return;
    void mic.enter(!calm);
    void camera.enter(false);
    return () => mic.leave();
  });

  $effect(() => {
    const shown = Math.min(step, NAME); // the last one looks the same
    if (windowHeight) scene.show(shown, top / windowHeight); // a minimised window may have none
  });

  function onkeydown(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey || e.repeat || step >= NAME) return;
    if (e.key === "Tab" || e.key === "Shift" || (e.target as Element).closest("button")) return;
    if (!ready) scene.hurry();
    else if (e.key === "ArrowLeft" && step) go(step - 1);
    else if (["Enter", " ", "ArrowRight"].includes(e.key)) go(step + 1);
  }

  const measure = (node: HTMLElement) => {
    const update = () => (top = node.offsetTop);
    const size = new ResizeObserver(update);
    size.observe(node);
    $effect(() => void (windowHeight && update()));
    return () => size.disconnect();
  };

  /** Read out at each step, and where Tab goes on from. */
  const heading = (node: HTMLElement) => node.focus({ preventScroll: true });

  /**
   * The bubble goes to where the app shows this person's picture, and turns into that. If they
   * added this device to others, there are servers in that place, and it only fades.
   */
  function land(node: Element) {
    if (app.me!.devices.length > 1) return fade(node, { duration: calm ? 0 : 300 });
    scene.picture ??= avatarArt(app.me!.key);
    return {
      duration: calm ? 0 : 1100,
      css: (t: number) => `opacity: ${Math.min(1, t * 6)}`,
      tick: () => {
        const place = document.querySelector("[data-own-picture]"); // a moment later
        if (place) scene.land(place.getBoundingClientRect());
      },
    };
  }
</script>

<svelte:window
  bind:innerHeight={windowHeight}
  {onkeydown}
  onfocus={refresh}
  onclick={() => !ready && scene.hurry()}
/>

<!-- Nobody should be heard while the window is closed. -->
<svelte:document onvisibilitychange={() => document.hidden && mic.leave()} />

<div class="fixed inset-0 z-30 overflow-hidden text-center" out:land>
  <canvas
    class="absolute inset-0 size-full"
    aria-hidden="true"
    {@attach (canvas) => {
      scene = new Scene(canvas, calm, mic.level, () => (ready = true));
      return () => scene.stop();
    }}
  ></canvas>
  <div class="drag absolute inset-x-0 top-0 h-10 short:h-7"></div>

  {#key visit}
    {const slide = $derived({ duration: calm ? 0 : 420, delay: calm ? 0 : 260, x: 40 * way })}
    {#if step >= NAME}
      <main
        class="absolute inset-x-0 top-(--bar) bottom-0"
        in:fade|global={{ duration: calm ? 0 : 450, delay: calm ? 0 : 550 }}
      >
        {#if step === NAME}
          <Naming
            {scene}
            bind:name
            bind:picture
            onback={() => go(step - 1)}
            onnext={() => go(step + 1)}
          />
        {:else}
          <Words {scene} {heading} {name} bind:picture bind:words onback={() => go(NAME)} />
        {/if}
      </main>
    {:else}
      <main
        class="scroll-thin absolute inset-x-0 bottom-20 flex max-h-[calc(100%-7.5rem)] flex-col items-center overflow-y-auto px-6 pt-10 transition-opacity duration-700 short:bottom-13 short:max-h-[calc(100%-5rem)] short:pt-5 {ready
          ? ''
          : 'opacity-0'}"
        in:fly|global={slide}
        out:fly|global={{ duration: calm ? 0 : 160, x: -24 * way }}
        {@attach measure}
      >
        {#if step === 0}
          <!-- The scene draws the name. -->
          <h1 class="sr-only" tabindex="-1" {@attach heading}>Sept</h1>
        {:else if step < ALLOW}
          {const { title, text, limit } = $derived(facts[step - 1])}
          <h1
            class="text-[clamp(1.7rem,3.4vh,2.3rem)] leading-tight font-semibold tracking-[-0.02em] text-balance outline-none short:text-[1.2rem]"
            tabindex="-1"
            {@attach heading}
          >
            {title}
          </h1>
          <p
            class="mt-2.5 max-w-[30em] text-[clamp(1rem,1.9vh,1.2rem)] text-pretty text-gray-200 short:mt-1.5 short:text-[0.9rem]"
          >
            {text}
          </p>
          {#if limit}
            <p
              class="mt-2 max-w-[37em] text-[clamp(0.88rem,1.65vh,1.05rem)] text-balance text-gray-400 short:mt-1 short:text-[0.8rem]"
            >
              {limit}
            </p>
          {/if}
        {:else}
          <Allowances {mic} {camera} {heading} />
        {/if}
      </main>
    {/if}
  {/key}

  {#if ready && step < NAME}
    <nav
      class="absolute inset-x-0 bottom-7 flex justify-center gap-2 short:bottom-3"
      aria-label="Setup"
      in:fade={{ duration: calm ? 0 : 500 }}
    >
      {#if step}<Button onclick={() => go(step - 1)}>Back</Button>{/if}
      <Button look="main" onclick={() => go(step + 1)}>Continue</Button>
    </nav>
  {/if}
  {#if step < ALLOW}
    <Button
      class="absolute top-4.5 right-4 mt-(--bar) text-gray-300"
      small
      onclick={() => go(NAME)}
    >
      Skip
    </Button>
  {/if}
</div>
