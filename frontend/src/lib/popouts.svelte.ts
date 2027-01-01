import { mount, unmount } from "svelte";
import PopOut from "../components/call/PopOut.svelte";
import { app } from "./app.svelte";
import { own } from "./own";
import { isWindows } from "./platform";
import { follow, opening, type Shown } from "./popout";
import { backend, call } from "./services";
import { load, save } from "./storage";

/** Someone's screen in a window of its own. */
export class Popout implements Shown {
  id = $state("");
  lost = false;
  waiting = 0;
  /** Whether it fills the screen. */
  filled = $state(false);
  view: Record<string, unknown> | null = null;
  /** What we filled. A window that loads again gets a new one. */
  page: Document | null = null;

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
  page.documentElement.classList.toggle("round", isWindows);
}

/** What a window shows, or nothing if that is from elsewhere. Then we may not look. */
function pageOf(opened: Window) {
  try {
    return opened.document;
  } catch {
    return null;
  }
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
  /** Whether they stay on top of everything else, also of other apps. */
  #onTop = $state(load("on-top", true));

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
      // Nothing is on top while one fills the screen, or it would hide whatever someone switches to.
      $effect(() => {
        if (!own) void backend.keepOnTop(this.#onTop && !this.#all.some((p) => p.filled));
      });
    });
    // They can't go on without this page.
    window.addEventListener("pagehide", () => {
      for (const { window } of this.#all) window.close();
    });
  }

  get onTop() {
    return this.#onTop;
  }

  set onTop(on: boolean) {
    this.#onTop = on;
    save("on-top", on);
  }

  has(id: string) {
    return this.#all.some((p) => p.id === id);
  }

  open(id: string, owner: string) {
    const picture = call.streams[id]?.getVideoTracks()[0]?.getSettings() ?? {};
    const { width, height } = opening(picture, this.#onTop);
    // Where it goes is up to popout_darwin.go and popout_windows.go.
    const opened = window.open("", "", `popup,width=${width},height=${height}`);
    if (!opened) return app.toast("error", "Couldn't open a window", "The system didn't allow it.");
    const popout = new Popout(id, owner, opened);
    this.#fill(popout);
    this.#all = [...this.#all, popout];
  }

  #fill(popout: Popout) {
    if (popout.view) void unmount(popout.view);
    const { window: opened } = popout;
    popout.page = opened.document;
    dress(popout.page);
    // On a Mac its own menu can reload it, which would leave it empty. WebKit ignores a close right
    // then. On Windows it may only now get the view that we made for it, and is filled again.
    opened.addEventListener("pagehide", () =>
      setTimeout(() => (isWindows ? this.#follow() : this.close(popout.id))),
    );
    popout.view = mount(PopOut, { target: popout.page.body, props: { popout } });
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
      const page = pageOf(popout.window);
      if (popout.window.closed || !follow(popout, now, taken)) this.#end(popout);
      else if (isWindows && page && page !== popout.page) this.#fill(popout);
    }
  }
}

export const popouts = new Popouts();
