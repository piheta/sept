import { backend } from "./services";
import { load, save } from "./storage";
import type { DesktopStatus, Place } from "./types";

/** Sept outside its window: what it tells people who look elsewhere, and whether it runs on. */
class Desktop {
  /** Whether this person wants notifications. The system has to let us, too. */
  wanted = $state(load("notifications", true));
  status = $state.raw<DesktopStatus | null>(null);

  async refresh() {
    this.status = await backend.desktopStatus();
  }

  want(on: boolean) {
    this.wanted = on;
    save("notifications", on);
  }

  /** Asks to be let to notify. A Mac shows that question once, and remembers the answer. */
  async ask() {
    await backend.allowNotifications().catch(() => false);
    await this.refresh();
  }

  /** Shows a notification, and returns whether the system took it. */
  async tell(place: Place, title: string, text: string): Promise<boolean> {
    if (!this.wanted) return false;
    try {
      // Windows refuses long ones, and nobody shows more than a few lines.
      await backend.notify(place, title, [...text].slice(0, 200).join(""));
      return true;
    } catch {
      return false;
    }
  }

  async change(what: "keepRunning" | "startAtLogin", on: boolean) {
    await backend[what](on);
    await this.refresh();
  }
}

export const desktop = new Desktop();
