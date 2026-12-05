import { reason } from "./reason";
import { backend } from "./services";
import type { Message } from "./types";

const PAGE = 50;

/** The messages of the text channel on screen. One instance per visit. */
export class Chat {
  messages = $state.raw<Message[]>([]);
  loading = $state(true);
  loadingOlder = $state(false);
  hasOlder = $state(false);
  error = $state("");
  /** First message that was unread when we arrived, for the divider. */
  firstUnread = $state("");
  /** Message to scroll to and highlight, once it is loaded. */
  target = $state("");

  #request = 0;

  constructor(
    readonly server: string,
    readonly channel: string,
    private unread: number,
    private me: string,
  ) {}

  async open() {
    this.loading = true;
    this.error = "";
    const limit = Math.min(Math.max(PAGE, this.unread + 10), 300);
    const request = ++this.#request;
    try {
      const page = await backend.messages(this.server, this.channel, "", limit);
      if (request !== this.#request) return;
      this.messages = page;
      this.hasOlder = page.length === limit;
      if (this.unread > 0) {
        const theirs = page.filter((m) => m.key !== this.me);
        this.firstUnread = theirs.at(-Math.min(this.unread, theirs.length))?.id ?? "";
      }
    } catch (err) {
      if (request === this.#request) this.error = reason(err);
    } finally {
      if (request === this.#request) this.loading = false;
    }
  }

  /** Reloads what is on screen, plus anything newer. */
  async refresh(attentive: boolean) {
    if (this.loading) return this.open();
    const request = ++this.#request;
    const before = this.messages;
    let page = await backend.messages(this.server, this.channel, "", before.length + PAGE);
    if (request !== this.#request) return;

    const oldest = before[0];
    if (oldest) page = page.filter((m) => m.sentAt >= oldest.sentAt);

    const newest = before.at(-1)?.sentAt ?? 0;
    if (!attentive && !this.firstUnread) {
      this.firstUnread = page.find((m) => m.sentAt > newest && m.key !== this.me)?.id ?? "";
    }
    this.messages = page;
  }

  async older(): Promise<boolean> {
    if (this.loadingOlder || !this.hasOlder || !this.messages.length) return false;
    this.loadingOlder = true;
    try {
      const page = await backend.messages(this.server, this.channel, this.messages[0].id, PAGE);
      const known = new Set(this.messages.map((m) => m.id));
      this.messages = [...page.filter((m) => !known.has(m.id)), ...this.messages];
      this.hasOlder = page.length === PAGE;
      return page.length > 0;
    } finally {
      this.loadingOlder = false;
    }
  }

  /** Pages back until the message is loaded, then highlights it. */
  async jump(id: string): Promise<boolean> {
    const has = () => this.messages.some((m) => m.id === id);
    while (!has() && this.hasOlder) if (!(await this.older())) break;
    if (!has()) return false;
    this.target = "";
    this.target = id;
    return true;
  }
}
