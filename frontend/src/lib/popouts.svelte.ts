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
      // Again for each new one, see KeepOnTop. Nothing is on top while one fills the screen, or it
      // would hide whatever someone switches to.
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
    const opened = window.open(
      "",
      "",
      `popup,width=${width},height=${height}${this.#corner(width, height)}`,
    );
    if (!opened) return app.toast("error", "Couldn't open a window", "The system didn't allow it.");
    dress(opened.document);
    const popout = new Popout(id, owner, opened);
    // Its own menu can reload it, which would leave it empty. WebKit ignores a close right then.
    opened.addEventListener("pagehide", () => setTimeout(() => this.close(popout.id)));
    popout.view = mount(PopOut, { target: opened.document.body, props: { popout } });
    this.#all = [...this.#all, popout];
  }

  /**
   * On Windows, one on top opens in the bottom right corner, above those in the way. On a Mac
   * popout_darwin.go finds the place.
   */
  #corner(width: number, height: number) {
    if (!isWindows || !this.#onTop) return "";
    const { availLeft, availTop } = screen as Screen & Record<"availLeft" | "availTop", number>;
    const tall = height + 48; // with its title bar
    const left = availLeft + screen.availWidth - width - 16;
    let top = availTop + screen.availHeight - tall;
    const taken = ({ window: w }: Popout) =>
      w.screenX + w.outerWidth > left && w.screenY < top + tall && w.screenY + w.outerHeight > top;
    for (let other; (other = this.#all.find(taken));) top = other.window.screenY - tall;
    return `,left=${left},top=${Math.max(availTop, top)}`;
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
