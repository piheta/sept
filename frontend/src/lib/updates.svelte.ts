import { app } from "./app.svelte";
import { keepDrafts, sending } from "./drafts.svelte";
import { openLink } from "./platform";
import { reason } from "./reason";
import { backend, call } from "./services";
import type { UpdateStatus } from "./types";

const releases = "https://github.com/piheta/sept/releases/latest";

class Updates {
  status = $state.raw<UpdateStatus | null>(null);
  /** How the last check that someone asked for went. */
  checked = $state<"" | "newest" | "failed">("");
  error = $state("");

  /** What the button does next. */
  label = $derived.by(() => {
    const { next, stage, done, fixed } = this.status ?? {};
    if (!next) return "";
    if (stage === "downloading") return `Updating ${done}%`;
    if (stage === "ready") return "Restart to update";
    return fixed ? `Get version ${next}` : `Update to ${next}`;
  });

  async start() {
    backend.on("update", (s) => (this.status = s));
    this.status = await backend.updateStatus();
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

  /** Downloads the update and restarts, though not in the middle of a call or while sending files. */
  async install() {
    const { stage, fixed } = this.status!;
    if (fixed) return openLink(releases);
    await app.attempt("Couldn't update", async () => {
      if (stage !== "ready") {
        await backend.downloadUpdate();
        if (call.status !== "idle" || sending()) return;
      }
      keepDrafts();
      await backend.restartUpdate();
    });
  }
}

export const updates = new Updates();
