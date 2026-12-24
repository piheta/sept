import { app, type Pane } from "./app.svelte";
import { canMove, canMoveServer, moveChannel, moveServer } from "./arrange.svelte";
import { isMuted, setMuted } from "./muted.svelte";
import { action, openMenu, type MenuItem } from "./overlay.svelte";
import { shrink, sizes } from "./picture";
import { copyImage, copyText } from "./platform";
import { backend, call } from "./services";
import { canSplit, isShown } from "./split.svelte";
import type { Channel, Server } from "./types";

async function copied(what: string, run: () => Promise<void>) {
  if (await app.attempt(`Couldn't copy the ${what}`, run)) {
    app.toast("info", "Copied", `The ${what} is on your clipboard.`);
  }
}

export const copy = (what: string, text: string) => copied(what, () => copyText(text));
/** `url` is where the picture is shown from. */
export const copyPicture = (url: string) => copied("picture", () => copyImage(url));

function mute(what: "server" | "channel" | "chat", server: string, channel = ""): MenuItem {
  const muted = isMuted(server, channel);
  return action(`${muted ? "Unmute" : "Mute"} ${what}`, muted ? "bell" : "bell-off", () =>
    setMuted(!muted, server, channel),
  );
}

export function serverMenu(event: MouseEvent, server: Server, below = false) {
  const items: MenuItem[] = [];
  if (!server.out) {
    items.push(
      action(
        "Invite people",
        "user-plus",
        () => (app.dialog = { kind: "invite", server: server.id }),
      ),
    );
  }
  if (server.owner) {
    items.push(
      action("Members", "users", () => (app.dialog = { kind: "members", server: server.id })),
      action("New channel", "plus", () => newChannel(server, "text")),
      action(
        "Rename server",
        "pencil",
        () => (app.dialog = { kind: "rename-server", server: server.id }),
      ),
      action("Change icon", "image", () => chooseIcon(server)),
    );
    if (server.icon) {
      items.push(
        action("Remove icon", "trash", () => {
          void app.attempt("Couldn't remove the icon", () =>
            backend.setServerIcon(server.id, null),
          );
        }),
      );
    }
    items.push(
      action(
        "Move to another node",
        "server",
        () => (app.dialog = { kind: "move-server", server: server.id }),
      ),
      action(
        "Reset invites",
        "reset",
        () => (app.dialog = { kind: "reset-invites", server: server.id }),
      ),
    );
  }
  if (canMoveServer(server, -1)) {
    items.push(action("Move up", "arrow-up", () => moveServer(server, -1)));
  }
  if (canMoveServer(server, 1)) {
    items.push(action("Move down", "arrow-down", () => moveServer(server, 1)));
  }
  items.push(
    mute("server", server.id),
    { type: "line" },
    server.out
      ? action("Remove from sidebar", "trash", () => leave(server), true)
      : action("Leave server", "log-out", () => leave(server), true),
  );
  openMenu(event, server.name, items, below);
}

/** Asks first, unless we are out of the server and there's nothing left of it here. */
export function leave(server: Server) {
  if (server.out && !server.channels.length) {
    void app.attempt("Couldn't remove the server", () => backend.leaveServer(server.id));
  } else {
    app.dialog = { kind: "leave-server", server: server.id };
  }
}

/** For someone who was removed. The invites they know don't work any more, so they need a new one. */
export async function letBackIn(server: Server, key: string) {
  const whom = app.nameOf(key, server);
  const removed = server.removed.map((m) => m.key).filter((k) => k !== key);
  const run = () => backend.newKey(server.id, removed);
  if (await app.attempt(`Couldn't let ${whom} back in`, run)) {
    app.dialog = { kind: "invite", server: server.id, whom };
  }
}

export function newChannel(server: Server, channelKind: "text" | "voice") {
  app.dialog = { kind: "channel", server: server.id, id: "", name: "", channelKind };
}

/** Asks for a picture or GIF and makes it the server's icon. */
function chooseIcon(server: Server) {
  const input = Object.assign(document.createElement("input"), {
    type: "file",
    accept: "image/*",
    hidden: true,
  });
  const done = () => input.remove();
  input.addEventListener("cancel", done);
  input.addEventListener("change", () => {
    const file = input.files?.[0];
    done();
    if (!file) return;
    const gif = file.type === "image/gif" ? file : undefined;
    void app.attempt("Couldn't change the icon", async () =>
      backend.setServerIcon(server.id, await shrink(file, sizes.icon), gif),
    );
  });
  document.body.append(input);
  input.click();
}

/** Shows a channel or chat next to the one open, or in place of the other of two. */
function beside(place: { server: string; channel: string } | { person: string }): MenuItem[] {
  if (!canSplit() || isShown(place)) return [];
  return [
    action("Open beside", "columns", () => {
      if ("person" in place) void app.placeChat(place.person, app.beside);
      else app.place(place.server, place.channel, app.beside);
    }),
  ];
}

export function channelMenu(event: MouseEvent, server: Server, channel: Channel) {
  const { id, name, kind: channelKind } = channel;
  const items = beside({ server: server.id, channel: id });
  // Voice channels have no messages. In a muted server there's no use in muting one more.
  if (channelKind === "text") {
    items.push(isMuted(server.id) ? mute("server", server.id) : mute("channel", server.id, id));
  }
  if (!server.owner) {
    if (!items.length) return event.preventDefault();
    return openMenu(event, name, items);
  }
  const moves: MenuItem[] = [];
  if (canMove(server, channel, -1)) {
    moves.push(action("Move up", "arrow-up", () => moveChannel(server, channel, -1)));
  }
  if (canMove(server, channel, 1)) {
    moves.push(action("Move down", "arrow-down", () => moveChannel(server, channel, 1)));
  }
  openMenu(event, name, [
    ...items,
    action("Rename channel", "pencil", () => {
      app.dialog = { kind: "channel", server: server.id, id, name, channelKind };
    }),
    ...moves,
    action(
      "Delete channel",
      "trash",
      () => (app.dialog = { kind: "delete-channel", server: server.id, id, name }),
      true,
    ),
  ]);
}

/** `server` and `pane` are where the menu was opened, by default the active pane. */
export function personMenu(
  event: MouseEvent,
  key: string,
  server: Server | null = app.server,
  pane: Pane = app.pane,
) {
  const name = app.nameOf(key, server);
  const items: MenuItem[] = [{ type: "profile", key, name }];
  const mine = key === app.me?.key;
  const inCall = app.callPeople.filter((p) => p.key === key);
  if (mine) {
    items.push(action("Edit profile", "pencil", () => app.openSettings("profile")));
  }
  if (mine && call.status !== "idle") {
    items.push(
      action(call.muted ? "Unmute" : "Mute", call.muted ? "mic" : "mic-off", () =>
        app.toggleMute(),
      ),
      action(
        call.deafened ? "Undeafen" : "Deafen",
        call.deafened ? "headphones" : "headphones-off",
        () => app.toggleDeafen(),
      ),
    );
  } else if (!mine && inCall.length) {
    items.push({ type: "volume", key, of: "mic" });
    if (
      inCall.some((p) => p.shares.some((s) => call.watching.includes(s.id) && s.kind === "screen"))
    )
      items.push({ type: "volume", key, of: "screen" });
    if (inCall.some((p) => p.shares.some((s) => s.kind === "camera"))) {
      const hidden = app.hiddenCameras.includes(key);
      items.push(
        action(hidden ? "Show camera" : "Hide camera", hidden ? "video" : "video-off", () =>
          app.hideCamera(key, !hidden),
        ),
      );
    }
  }
  const person = app.people.find((p) => p.key === key);
  if (person) {
    if (!mine && !isShown({ person: key })) {
      items.push(action("Message", "message", () => void app.openChat(key)));
    }
    items.push(...beside({ person: key }));
    if (!mine && person.chat) items.push(mute("chat", person.chat.id));
  }
  const member = server?.members.find((m) => m.key === key);
  if (!mine && member && pane.mention && server === pane.server && !server?.peer) {
    items.push(
      action("Mention", "at", () => {
        app.drawer = false;
        pane.mention?.(member);
      }),
    );
  }
  items.push(action("Copy public key", "copy", () => void copy("public key", key)));
  if (!mine && server?.owner) {
    const remove = () => (app.dialog = { kind: "remove-member", server: server.id, person: key });
    if (member) {
      items.push(
        { type: "line" },
        action(`Remove from ${server.name}`, "user-minus", remove, true),
      );
    } else if (server.removed.some((m) => m.key === key)) {
      const back = () => void letBackIn(server, key);
      items.push({ type: "line" }, action(`Let back into ${server.name}`, "user-plus", back));
    }
  }
  openMenu(event, name, items);
}

/** For a screen that we watch. Its volume button only opens the slider, `below` itself. */
export function screenMenu(event: MouseEvent, id: string, owner: string, below = false) {
  const items: MenuItem[] = [{ type: "volume", key: owner, of: "screen" }];
  if (!below) items.push(action("Stop watching", "eye-off", () => call.unwatch(id)));
  openMenu(event, `${app.nameOf(owner, app.callServer)}'s screen`, items, below);
}
