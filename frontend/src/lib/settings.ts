import type { SettingsSection } from "./app.svelte";

export const settingsPages: { id: SettingsSection; label: string }[] = [
  { id: "profile", label: "Profile" },
  { id: "audio", label: "Voice and video" },
  { id: "connection", label: "Connection" },
  { id: "notifications", label: "Notifications" },
  { id: "shortcuts", label: "Shortcuts" },
  { id: "updates", label: "Updates" },
];
