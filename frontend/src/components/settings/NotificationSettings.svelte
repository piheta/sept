<script lang="ts">
  import { app } from "../../lib/app.svelte";
  import { desktop } from "../../lib/desktop.svelte";
  import { isMac } from "../../lib/platform";
  import Toggle from "../ui/Toggle.svelte";

  const status = $derived(desktop.status);
  const refresh = () => void app.attempt("Couldn't read the settings", () => desktop.refresh());

  $effect(refresh);

  const change = (what: "keepRunning" | "startAtLogin", on: boolean) =>
    app.attempt("Couldn't change the setting", () => desktop.change(what, on));
</script>

<!-- They may come back from the system's settings, where they allowed notifications. -->
<svelte:window onfocus={refresh} />

<Toggle
  label="Notifications"
  hint={desktop.wanted && status && !status.notifies
    ? `Your ${isMac ? "Mac" : "system"} doesn't let Sept show them. Allow them in its settings.`
    : "New messages, while you're not looking at Sept"}
  checked={desktop.wanted}
  onchange={(on) => desktop.want(on)}
/>
<Toggle
  label="Sounds"
  hint="New messages, and people joining or leaving your call"
  checked={app.soundsOn}
  onchange={(on) => app.setSounds(on)}
/>
{#if status?.tray}
  <Toggle
    label="Keep running when the window is closed"
    hint="You still get messages, but leave your call. To quit Sept, use its icon {isMac
      ? 'in the menu bar'
      : 'next to the clock'}."
    checked={status.keeps}
    onchange={(on) => change("keepRunning", on)}
  />
{/if}
{#if status}
  <Toggle
    label="Start when you log in"
    hint={status.tray && status.keeps ? "Without opening the window" : ""}
    checked={status.atLogin}
    onchange={(on) => change("startAtLogin", on)}
  />
{/if}
