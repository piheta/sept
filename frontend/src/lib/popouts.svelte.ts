import { mount, unmount } from "svelte";
import PopOut from "../components/call/PopOut.svelte";
import { app } from "./app.svelte";
import { follow, type Shown } from "./popout";
import { call } from "./services";

/** Someone's screen in a window of its own. */
export class Popout implements Shown {
  id = $state("");
  lost = false;
  waiting = 0;
  view: Record<string, unknown> | null = null;

  constructor(
    id: string,
    readonly owner: string,
    readonly window: Window,
  ) {
    this.id = id;
  }
}

/**
 * Opens our look in a new window. As text, because WebView2 only passes on our files to the
 * main window.
 */
function dress(page: Document) {
  const style = page.createElement("style");
  style.textContent = [...document.styleSheets]
    .flatMap((sheet) => [...sheet.cssRules])
    .map((rule) => rule.cssText)
    .join("\n");
  page.head.append(style);
  page.documentElement.lang = "en";
}

/**
 * Screens in windows of their own. The page opens those itself, so they share its memory and
 * show the same stream: nothing is received or decoded for them a second time. Their sound
 * keeps coming from the call.
 *
 * Our own have none. In a window that fills the screen we share, a screen would show itself
 * at its full size, and nothing that moves on it would ever go away.
 */
class Popouts {
  #all = $state.raw<Popout[]>([]);

  constructor() {
    $effect.root(() => {
      $effect(() => this.#follow());
      // Also by the clock: a window that was closed doesn't say so on every system, and one
      // that waits for its screen gives up at some point.
      $effect(() => {
        if (!this.#all.length) return;
        const timer = setInterval(() => this.#follow(), 250);
        return () => clearInterval(timer);
      });
    });
    // They can't go on without this page.
    window.addEventListener("pagehide", () => {
      for (const { window } of this.#all) window.close();
    });
  }

  has(id: string) {
    return this.#all.some((p) => p.id === id);
  }

  open(id: string, owner: string) {
    const { width = 16, height = 9 } = call.streams[id]?.getVideoTracks()[0]?.getSettings() ?? {};
    const size = `width=960,height=${Math.round((960 * height) / width) || 540}`;
    const opened = window.open("", "", `popup,${size}`);
    if (!opened) return app.toast("error", "Couldn't open a window", "The system didn't allow it.");
    dress(opened.document);
    const popout = new Popout(id, owner, opened);
    // Its own menu can reload it, which would leave it empty. WebKit ignores a close right then.
    opened.addEventListener("pagehide", () => setTimeout(() => this.close(popout.id)));
    popout.view = mount(PopOut, { target: opened.document.body, props: { popout } });
    this.#all = [...this.#all, popout];
  }

  close(id: string) {
    const popout = this.#all.find((p) => p.id === id);
    if (popout) this.#end(popout);
  }

  #end(popout: Popout) {
    this.#all = this.#all.filter((p) => p !== popout);
    if (popout.view) void unmount(popout.view);
    popout.window.close();
  }

  /** Keeps the windows in step with the call, see popout.ts. */
  #follow() {
    const { status, watching } = call;
    const now = { status, watching, people: app.callPeople };
    for (const popout of this.#all) {
      const taken = this.#all.map((p) => p.id);
      if (popout.window.closed || !follow(popout, now, taken)) this.#end(popout);
    }
  }
}

export const popouts = new Popouts();
