<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { action, openMenu, tip } from "../../lib/overlay.svelte";
  import { backend } from "../../lib/services";
  import { shortMonthOf, startOf, whenIs } from "../../lib/time";
  import type { Plan, Server } from "../../lib/types";
  import Avatar from "../ui/Avatar.svelte";
  import Button from "../ui/Button.svelte";
  import IconButton from "../ui/IconButton.svelte";

  let { server, plan, now }: { server: Server; plan: Plan; now: number } = $props();

  /** How many people show with their picture. */
  const FACES = 4;
  const me = $derived(app.me?.key ?? "");
  const going = $derived(plan.going.includes(me));
  const mine = $derived(plan.key === me);
  const deletes = $derived(mine || app.can(server, "delete"));
  const start = $derived(startOf(plan.start));
  const call = $derived(server.channels.find((c) => c.id === plan.channel));
  const names = $derived(app.namesOf(plan.going, server, 20));

  const say = (on: boolean) =>
    app.attempt("Couldn't tell the others", () => backend.react(server.id, plan.id, "going", on));

  function menu(e: MouseEvent) {
    const about = { server: server.id, plan };
    const edit = action("Edit plan", "pencil", () => (app.dialog = { kind: "plan", ...about }));
    openMenu(e, plan.name, [
      ...(mine ? [edit] : []),
      action("Delete plan", "trash", () => (app.dialog = { kind: "delete-plan", ...about }), true),
    ]);
  }
</script>

<li
  class="group card flex flex-wrap items-center gap-x-3 gap-y-2 bg-panel p-2.5"
  oncontextmenu={deletes ? menu : undefined}
>
  <time
    datetime={plan.start}
    class="flex size-12 shrink-0 flex-col items-center justify-center rounded-md bg-lift"
  >
    <span class="text-[0.72rem] leading-4 text-gray-300">{shortMonthOf(start)}</span>
    <span class="text-[1.2rem] leading-5 font-bold">{start.getDate()}</span>
  </time>
  <div class="min-w-0 flex-1 basis-36">
    <div class="flex items-center gap-1">
      <h3 class="truncate font-semibold">{plan.name}</h3>
      {#if deletes}
        <IconButton
          icon="more"
          label="{plan.name} options"
          size="xs"
          aria-haspopup="menu"
          class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
          onclick={menu}
        />
      {/if}
    </div>
    <p class="text-[0.88rem] text-gray-400">{whenIs(plan, now)}{call ? `, in ${call.name}` : ""}</p>
  </div>
  <div class="ml-auto flex items-center gap-3">
    {#if plan.going.length}
      <span
        role="img"
        aria-label="Going: {names}"
        class="flex items-center text-[0.85rem] text-gray-400 tabular-nums"
        {@attach tip(names)}
      >
        {#each plan.going.slice(0, FACES) as key (key)}
          <Avatar id={key} size="1.5rem" class="not-first:-ml-1" />
        {/each}
        {#if plan.going.length > FACES}
          <span class="ml-1.5">+{plan.going.length - FACES}</span>
        {/if}
      </span>
    {/if}
    <Button
      small
      look={going ? "glass" : "main"}
      icon={going ? "check" : undefined}
      aria-pressed={going}
      onclick={() => say(!going)}
    >
      {going ? "Going" : "I'm in"}
    </Button>
  </div>
</li>
