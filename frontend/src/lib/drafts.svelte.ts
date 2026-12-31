import { untrack } from "svelte";
import { app } from "./app.svelte";
import { kindOf, MAX_FILES, MAX_SIZE, measure } from "./files";
import { own } from "./own";
import { withoutPlace } from "./place";
import { backend } from "./services";
import { forget, load, save, saved } from "./storage";
import type { Message, Place } from "./types";

/** A file that is about to be sent. */
export interface Attached {
  id: number;
  file: File;
  /** Address of the picture, if it is one. */
  preview: string;
}

/** Files that are on their way, along with the message they belong to. */
export class Outgoing {
  readonly label: string;
  readonly total: number;
  done = $state(0);
  #abort = new AbortController();

  constructor(private files: Attached[]) {
    this.label = files.length === 1 ? files[0].file.name : `${files.length} files`;
    this.total = files.reduce((sum, { file }) => sum + file.size, 0);
  }

  get cancelled() {
    return this.#abort.signal.aborted;
  }

  cancel() {
    this.#abort.abort();
  }

  async upload(server: string): Promise<string[]> {
    const ids: string[] = [];
    let before = 0;
    try {
      for (const { file: chosen } of this.files) {
        const file = await withoutPlace(chosen);
        const size = await measure(file);
        this.#abort.signal.throwIfAborted();
        const onprogress = (done: number) => (this.done = before + done);
        ids.push(await backend.upload(server, file, size, onprogress, this.#abort.signal));
        before += file.size;
      }
      return ids;
    } catch (err) {
      ids.forEach(backend.dropUpload);
      throw err;
    }
  }
}

let nextId = 1;

/** Texts from before the app restarted for an update. */
const kept: Record<string, string> = own ? {} : load("drafts", {});
if (Object.keys(kept).length) save("drafts", {});

/** What is being written in a channel, kept for as long as the app is open. */
export class Draft {
  text = $state("");
  reply = $state.raw<Message | null>(null);
  files = $state.raw<Attached[]>([]);
  outgoing = $state.raw<Outgoing[]>([]);
  /** Who a typed @name stands for. */
  readonly chosen = new Map<string, string>();

  constructor(
    readonly server: string,
    readonly channel: string,
  ) {}

  attach(files: Iterable<File>) {
    for (const file of files) {
      if (this.files.length >= MAX_FILES) {
        app.toast("error", "Too many files", `A message can have at most ${MAX_FILES}.`);
        return;
      }
      if (!file.size) {
        app.toast("error", "Can't send that", `${file.name} is empty or a folder.`);
      } else if (file.size > MAX_SIZE) {
        app.toast("error", "Too large", `${file.name} is over ${MAX_SIZE >> 20} MB.`);
      } else {
        const picture = kindOf({ type: file.type, width: 1, height: 1 }) === "image";
        const preview = picture ? URL.createObjectURL(file) : "";
        this.files = [...this.files, { id: nextId++, file, preview }];
      }
    }
  }

  detach(id: number) {
    const gone = this.files.find((f) => f.id === id);
    if (gone?.preview) URL.revokeObjectURL(gone.preview);
    this.files = this.files.filter((f) => f.id !== id);
  }

  /** Sends the draft, with `body` as its text. The next one can be written meanwhile. */
  async send(body: string) {
    const { text, reply, files } = this;
    if (!body && !files.length) return;
    this.text = "";
    this.reply = null;
    this.files = [];
    const out = files.length ? new Outgoing(files) : null;
    if (out) this.outgoing = [...this.outgoing, out];
    let ids: string[] = [];
    try {
      if (out) ids = await out.upload(this.server);
      await backend.send(this.server, this.channel, body, reply?.id ?? "", ids);
      for (const { preview } of files) if (preview) URL.revokeObjectURL(preview);
    } catch (err) {
      ids.forEach(backend.dropUpload);
      if (!out?.cancelled) app.fail("Couldn't send", err);
      // Give everything back unless something new was written meanwhile.
      if (!this.text && !this.reply) Object.assign(this, { text, reply });
      this.files = [...files, ...this.files];
    } finally {
      this.outgoing = this.outgoing.filter((o) => o !== out);
    }
  }
}

const drafts = new Map<string, Draft>();

export function draftOf(server: string, channel: string): Draft {
  const key = `${server}/${channel}`;
  let draft = drafts.get(key);
  if (!draft) {
    drafts.set(key, (draft = new Draft(server, channel)));
    draft.text = kept[key] ?? "";
    delete kept[key];
    if (own) receive(draft);
  }
  return draft;
}

/** What is being written in a chat, on its way to that chat's window or back. */
type Passed = { text: string; reply: Message | null; chosen: [string, string][] };
const PASSED = "passed/";

/** Adds it after what is written here already, on a new line. */
function receive(draft: Draft) {
  const got = load<Passed | null>(`${PASSED}${draft.server}/${draft.channel}`, null);
  if (!got) return;
  draft.text = [draft.text, got.text].filter(Boolean).join("\n");
  draft.reply ??= got.reply;
  for (const [name, key] of got.chosen) draft.chosen.set(name, key);
}

/** In the window of a chat: keeps what is written there within reach of the main window. */
export function keepPassed({ server, channel, text, reply, chosen }: Draft) {
  const now: Passed = { text, reply, chosen: [...chosen] };
  save(`${PASSED}${server}/${channel}`, now);
}

/**
 * Leaves what is written for the window that a chat is about to get. Files can't go along, so
 * with some, all of it stays here: both windows can write in the chat.
 */
export function pass({ server, channel }: Place) {
  const draft = draftOf(server, channel);
  const stays = draft.files.length > 0 || draft.outgoing.length > 0;
  keepPassed(stays ? new Draft(server, channel) : draft);
  if (stays) return;
  Object.assign(draft, { text: "", reply: null });
  draft.chosen.clear();
}

/** Takes back what was written in windows that aren't there any more, also after a restart. */
export function gather(windows: Place[]) {
  const there = windows.map((w) => `${PASSED}${w.server}/${w.channel}`);
  for (const key of saved(PASSED)) {
    if (there.includes(key)) continue;
    const [server, channel] = key.slice(PASSED.length).split("/");
    receive(draftOf(server, channel));
    forget(key);
  }
}

/** Saves the texts, for a restart. */
export function keepDrafts() {
  const texts = Object.fromEntries([...drafts].map(([key, { text }]) => [key, text]));
  save("drafts", { ...kept, ...texts });
}

let unsaved = $state(0);

/** Tells, for as long as a component is there, whether something is being written in it. */
export function writing(is: () => boolean) {
  $effect(() => {
    if (!is()) return;
    untrack(() => unsaved++);
    return () => {
      untrack(() => unsaved--);
    };
  });
}

/** Whether closing the window of a chat would lose something that the main one can't take over. */
export const holding = ({ files, outgoing }: Draft) =>
  unsaved > 0 || files.length > 0 || outgoing.length > 0;

/** Whether a restart would lose something that `keepDrafts` doesn't save. */
export const losing = () =>
  unsaved > 0 ||
  [...drafts.values()].some((d) => {
    const server = app.find(d.server);
    const channel = server?.channels.find((c) => c.id === d.channel);
    // Where nobody can send or clear it any more, there's nothing to lose.
    if (!server || server.out || !channel || !app.canWrite(server, channel)) return false;
    return d.reply || d.files.length || d.outgoing.length;
  });
