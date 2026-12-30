import { app } from "./app.svelte";
import { keepDrafts, losing } from "./drafts.svelte";
import { overlay } from "./overlay.svelte";
import { openLink } from "./platform";
import { reason } from "./reason";
import { backend, call } from "./services";
import type { UpdateStatus } from "./types";

const releases = "https://github.com/piheta/sept/releases/latest";
const news = "https://sept.chat/release-notes";

class Updates {
  status = $state.raw<UpdateStatus | null>(null);
  /** How the last check that someone asked for went. */
  checked = $state<"" | "newest" | "failed">("");
  error = $state("");
  /** Someone has seen that this version is new. */
  #seen = $state(false);
  /** Whether to say so. */
  isNew = $derived(!!this.status?.updated && !this.#seen);

  /** What the button does, if there is something to do. */
  label = $derived.by(() => {
    const { next, stage, fixed } = this.status ?? {};
    if (fixed) return `Get version ${next}`;
    return stage === "ready" ? "Restart to update" : "";
  });

  async start() {
    backend.on("update", (s) => (this.status = s));
    backend.on("idle", () => {
      if (!app.me || call.status !== "idle" || overlay.dialogs || losing()) return;
      this.#restart().catch(() => {}); // it is in the log, and the button tries again
    });
    this.status = await backend.pageShown();
  }

  async check() {
    this.checked = "";
    try {
      await backend.checkUpdate();
      if (!this.status?.next) this.checked = "newest";
    } catch (err) {
      this.checked = "failed";
      this.error = reason(err);
    }
  }

  install() {
    if (this.status!.fixed) return openLink(releases);
    return app.attempt("Couldn't update", () => this.#restart());
  }

  seen() {
    this.#seen = true;
  }

  /** Shows what each version brought. */
  readNews() {
    this.seen();
    return app.attempt("Couldn't open the website", () => openLink(news));
  }

  #restart() {
    keepDrafts();
    return backend.restartUpdate();
  }
}

export const updates = new Updates();
