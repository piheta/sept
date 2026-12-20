<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { keyLabel } from "../../lib/platform";
  import { backend, call } from "../../lib/services";
  import { settingsPages } from "../../lib/settings";
  import { localShortcuts, shortcuts } from "../../lib/shortcuts";
  import Header from "../Header.svelte";
  import IconButton from "../ui/IconButton.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import AudioSettings from "./AudioSettings.svelte";
  import NodeSettings from "./NodeSettings.svelte";
  import ProfileSettings from "./ProfileSettings.svelte";
  import UpdateSettings from "./UpdateSettings.svelte";

  const setDirect = (on: boolean) =>
    on ? backend.setDirect(true) : call.leaveDirect(() => backend.setDirect(false));

  const close = () => app.showTab("servers");

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !e.defaultPrevented && !app.dialog && !app.drawer) close();
  }
</script>

<svelte:window {onkeydown} />

<section class="flex min-h-0 flex-1 flex-col rounded-md bg-panel" aria-label="Settings">
  <Header title={settingsPages.find((p) => p.id === app.section)?.label ?? ""}>
    <IconButton icon="x" label="Close settings" size="lg" onclick={close} />
  </Header>

  <div class="scroll-thin min-h-0 flex-1 overflow-y-auto p-3">
    <div class="max-w-xl">
      {#if app.section === "profile" && app.me}
        <ProfileSettings me={app.me} />
      {:else if app.section === "audio"}
        <AudioSettings />
      {:else if app.section === "connection"}
        <Toggle
          label="Connect directly when possible"
          hint="People in your servers can see your IP address."
          checked={app.snapshot?.direct ?? false}
          onchange={(on) => app.attempt("Couldn't change the setting", () => setDirect(on))}
        />
        <NodeSettings />
      {:else if app.section === "notifications"}
        <Toggle
          label="Sounds"
          hint="New messages, and people joining or leaving your call"
          checked={app.soundsOn}
          onchange={(on) => app.setSounds(on)}
        />
      {:else if app.section === "updates"}
        <UpdateSettings />
      {:else if app.section === "shortcuts"}
        {#each [["Anywhere", shortcuts], ["Writing and messages", localShortcuts]] as const as [title, list] (title)}
          <h2 class="mt-4 mb-1 text-[0.85rem] text-gray-400 first-of-type:mt-0">{title}</h2>
          <dl>
            {#each list as { keys, label } (keys)}
              <div
                class="flex items-center justify-between gap-4 border-b border-line py-1.5 text-[0.92rem]"
              >
                <dt>{label}</dt>
                <dd>
                  <kbd
                    class="rounded bg-white/8 px-1.5 py-0.5 font-sans text-[0.82rem] text-gray-300"
                  >
                    {keyLabel(keys)}
                  </kbd>
                </dd>
              </div>
            {/each}
          </dl>
        {/each}
      {/if}
    </div>
  </div>
</section>
