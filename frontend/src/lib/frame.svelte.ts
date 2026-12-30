import { mocked } from "./mocked";
import { isWindows } from "./platform";

export type Command = "Minimise" | "ToggleMaximise" | "Close";

/** The window on Windows, where TitleBar.svelte draws what Windows would. */
class Frame {
  maximised = $state(false);

  constructor() {
    if (!isWindows || mocked) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    addEventListener("resize", () => {
      clearTimeout(timer);
      timer = setTimeout(() => void this.#look(), 80);
    });
    void this.#look();
  }

  async #look() {
    const { Window } = await import("@wailsio/runtime");
    this.maximised = await Window.IsMaximised();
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
