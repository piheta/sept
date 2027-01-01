import { mocked } from "./mocked";
import { isWindows } from "./platform";
import { backend } from "./services";

export type Command = "Minimise" | "ToggleMaximise" | "Close";

/** The window on Windows, where the page draws what Windows would: see TitleBar.svelte. */
class Frame {
  maximised = $state(false);
  /** Whether that goes for its corners as well. */
  #square = false;

  constructor() {
    if (!isWindows || mocked) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    addEventListener("resize", () => {
      clearTimeout(timer);
      timer = setTimeout(() => void this.#look(), 80);
    });
    void this.#look();
    void backend.roundCorners().then((yes) => {
      this.#square = yes;
      this.#draw();
    });
  }

  #draw() {
    document.documentElement.classList.toggle("round", this.#square && !this.maximised);
  }

  async #look() {
    const { Window } = await import("@wailsio/runtime");
    this.maximised = await Window.IsMaximised();
    this.#draw();
    // Then there is nothing to resize, and the button in the corner needs the edge.
    const { _wails } = window as unknown as { _wails: { setResizable(on: boolean): void } };
    _wails.setResizable(!this.maximised);
  }

  async run(what: Command) {
    if (mocked) return;
    const { Window } = await import("@wailsio/runtime");
    await Window[what]();
  }
}

export const frame = new Frame();
