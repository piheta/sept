import { app } from "./app.svelte";
import { unreadIn } from "./muted.svelte";
import { own } from "./own";
import { matches } from "./platform";
import { backend } from "./services";
import { sidebar } from "./sidebar.svelte";

interface Shortcut {
  keys: string;
  label: string;
  run: () => void;
  /** For the call, wherever we are: it also works in the window of a screen. */
  call?: boolean;
  /** From the window of a chat, it brings the main one to the front. Others do nothing there. */
  main?: boolean;
}

/** Moves to the next channel of the same list, skipping to unread ones if asked. */
function step(by: number, unreadOnly: boolean) {
  const channels = app.server?.channels.filter((c) => c.kind === "text") ?? [];
  if (!app.server || !channels.length) return;
  let at = channels.findIndex((c) => c.id === app.channelId);
  if (at < 0 && by < 0) at = 0; // from a server's page to the last one
  for (let i = 1; i <= channels.length; i++) {
    const next = channels[(((at + by * i) % channels.length) + channels.length) % channels.length];
    if (next.id === app.channelId || (unreadOnly && !unreadIn(app.server, next))) continue;
    app.open(app.server.id, next.id);
    return;
  }
}

export const shortcuts: Shortcut[] = [
  { keys: "mod+k", label: "Go to a channel", run: () => app.search(), main: true },
  { keys: "mod+f", label: "Search messages", run: () => app.search(), main: true },
  { keys: "alt+up", label: "Previous channel", run: () => step(-1, false) },
  { keys: "alt+down", label: "Next channel", run: () => step(1, false) },
  { keys: "alt+shift+up", label: "Previous unread channel", run: () => step(-1, true) },
  { keys: "alt+shift+down", label: "Next unread channel", run: () => step(1, true) },
  { keys: "mod+shift+m", label: "Mute or unmute", run: () => app.toggleMute(), call: true },
  { keys: "mod+shift+d", label: "Deafen or undeafen", run: () => app.toggleDeafen(), call: true },
  {
    keys: "mod+shift+u",
    label: "Show or hide people",
    run: () => {
      app.showTab(app.tab === "people" ? "servers" : "people");
      sidebar.open();
    },
  },
  { keys: "mod+s", label: "Show or hide the sidebar", run: () => sidebar.toggle() },
  { keys: "mod+,", label: "Settings", run: () => app.openSettings(), main: true },
];

/** Keys that belong to the message box or a focused message. */
export const localShortcuts: { keys: string; label: string }[] = [
  { keys: "enter", label: "Send" },
  { keys: "shift+enter", label: "New line" },
  { keys: "up", label: "Edit your last message (when the box is empty)" },
  { keys: "mod+b", label: "Bold" },
  { keys: "mod+i", label: "Italic" },
  { keys: "mod+u", label: "Underline" },
  { keys: "mod+e", label: "Code, or a block of it for several lines" },
  { keys: "r", label: "Reply to the focused message" },
  { keys: "e", label: "Edit the focused message" },
  { keys: "c", label: "Copy the focused message" },
];

/** Behind an open dialog only the call toggles make sense. */
const works = (s: Shortcut) => !app.dialog || s.keys.startsWith("mod+shift+");

export function onshortcut(e: KeyboardEvent) {
  if (e.defaultPrevented || !app.me || e.isComposing) return;
  const hit = shortcuts.find((s) => matches(e, s.keys));
  if (!hit || !works(hit)) return;
  e.preventDefault();
  if (!own) hit.run();
  else if (hit.call || hit.main) void backend.pressInMain(hit.keys, !!hit.main);
}

/** Runs one that was pressed in the window of a chat, unless a dialog of ours is in its way. */
export function press(keys: string) {
  const hit = shortcuts.find((s) => s.keys === keys);
  if (hit && works(hit)) hit.run();
}

/** In the window of a screen. The others would do something in the main window, out of sight. */
export function oncallshortcut(e: KeyboardEvent) {
  if (shortcuts.some((s) => s.call && matches(e, s.keys))) onshortcut(e);
}
