import { load, save } from "./storage";

/** The narrowest it gets. Pulled in further than GONE, it hides. */
export const NARROWEST = 180;
const GONE = 110;
/** A window this narrow has no room for it beside a chat. */
const TINY = 450;
/** How long it takes to slide in and out. Reduced motion shortens it in app.css. */
export const MS = 220;

class Sidebar {
  /** How wide the window is. Set by the layout. */
  room = $state(innerWidth);
  #width = $state(load("sidebar-width", NARROWEST));
  #hidden = $state(load("sidebar-hidden", false));
  #over = $state(false);
  /** Whether it looks like something above the chat. It does until it's out of the way again. */
  floats = $state(false);
  /** True for a moment while it comes or goes, so that the chat beside it slides along. */
  sliding = $state(false);
  #landing: ReturnType<typeof setTimeout> | undefined;
  #sliding: ReturnType<typeof setTimeout> | undefined;

  tiny = $derived(this.room <= TINY);
  /** Whether the chat has the whole window. */
  hidden = $derived(this.#hidden || this.tiny);
  shown = $derived(!this.hidden || this.over);
  width = $derived(Math.min(this.#width, this.room / 2));
  /** What `toggle` does now. */
  label = $derived.by(() => {
    if (!this.shown) return "Show sidebar";
    return !this.hidden || this.tiny ? "Hide sidebar" : "Keep sidebar";
  });

  /** While it's hidden, it can lie over the chat, until something is chosen in it. */
  get over() {
    return this.#over;
  }

  #lie(over: boolean) {
    this.#over = over;
    clearTimeout(this.#landing);
    if (over) this.floats = true;
    else this.#landing = setTimeout(() => (this.floats = false), MS);
  }

  #hide(on: boolean) {
    if (on === this.#hidden) return;
    this.#hidden = on;
    this.sliding = true;
    clearTimeout(this.#sliding);
    this.#sliding = setTimeout(() => (this.sliding = false), MS);
  }

  /** Hides it, or brings it back for good. In a tiny window that is only until something is chosen. */
  toggle() {
    if (this.tiny) return this.#lie(!this.over);
    this.#lie(false);
    this.#hide(!this.#hidden);
    save("sidebar-hidden", this.#hidden);
  }

  /** Shows it if it's hidden, for whoever wants something in it. */
  open() {
    if (this.hidden) this.#lie(true);
  }

  close() {
    if (this.over) this.#lie(false);
  }

  resize(width: number, done: boolean) {
    this.close();
    this.#hide(width < GONE);
    if (!this.#hidden) {
      this.#width = Math.round(Math.min(Math.max(width, NARROWEST), this.room / 2));
    }
    if (!done) return;
    save("sidebar-hidden", this.#hidden);
    save("sidebar-width", this.#width);
  }
}

export const sidebar = new Sidebar();
