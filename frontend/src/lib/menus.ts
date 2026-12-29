import { app, type Pane } from "./app.svelte";
import { channelStep, roleStep, serverStep } from "./arrange.svelte";
import { isMuted, setMuted } from "./muted.svelte";
import { action, openMenu, type MenuItem } from "./overlay.svelte";
import { canPopOut, copyImage, copyText } from "./platform";
import { popouts } from "./popouts.svelte";
import { rolesOf } from "./roles";
import { backend, call } from "./services";
import { canSplit, isShown } from "./split.svelte";
import type { Channel, Message, Role, Server } from "./types";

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

/** Moves something up or down, as far as `step` finds that it can. */
function moves(step: (by: -1 | 1) => (() => void) | null): MenuItem[] {
  const [up, down] = [step(-1), step(1)];
  return [
    ...(up ? [action("Move up", "arrow-up", up)] : []),
    ...(down ? [action("Move down", "arrow-down", down)] : []),
  ];
}

export function serverMenu(event: MouseEvent, server: Server, below = false) {
  const items: MenuItem[] = [];
  if (!server.out && !below) {
    items.push(action("Open its page", "home", () => app.open(server.id)));
  }
  if (app.can(server, "channels")) {
    items.push(
      action("New channel", "hash", () => (app.dialog = { kind: "channel", server: server.id })),
    );
  }
  if (server.owner) {
    items.push(
      action("Roles", "shield", () => (app.dialog = { kind: "roles", server: server.id })),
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
  items.push(
    ...moves((by) => serverStep(server, by)),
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

/** Puts a message on the server's page, or takes it off again. */
export function pin(server: Server, { id }: Message): MenuItem {
  const pinned = server.pinned.some((m) => m.id === id);
  return action(pinned ? "Unpin" : "Pin", pinned ? "pin-off" : "pin", async () => {
    const done = await app.attempt(`Couldn't ${pinned ? "unpin" : "pin"} it`, () =>
      backend.pin(server.id, id, !pinned),
    );
    if (done && !pinned) app.toast("info", "Pinned", `It's on the page of ${server.name} now.`);
  });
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
  const about = { server: server.id, channel };
  const items = beside({ server: server.id, channel: channel.id });
  // Voice channels have no messages. In a muted server there's no use in muting one more.
  if (channel.kind === "text") {
    items.push(
      isMuted(server.id) ? mute("server", server.id) : mute("channel", server.id, channel.id),
    );
  }
  if (app.can(server, "channels")) {
    items.push(
      action("Edit channel", "pencil", () => (app.dialog = { kind: "channel", ...about })),
      ...moves((by) => channelStep(server, channel, by)),
      action(
        "Delete channel",
        "trash",
        () => (app.dialog = { kind: "delete-channel", ...about }),
        true,
      ),
    );
  }
  if (!items.length) return event.preventDefault();
  openMenu(event, channel.name, items);
}

/** For a role in the list of them, which is also in order. */
export function roleMenu(event: MouseEvent, server: Server, role: Role) {
  const about = { server: server.id, role };
  openMenu(event, role.name, [
    action("Edit role", "pencil", () => (app.dialog = { kind: "role", ...about })),
    ...moves((by) => roleStep(server, role, by)),
    action("Delete role", "trash", () => (app.dialog = { kind: "delete-role", ...about }), true),
  ]);
}

/** Gives someone a role of a server, or takes it from them. */
function roleTick(server: Server, person: string, role: Role): MenuItem {
  const has = () =>
    !!app.find(server.id)?.members.some((m) => m.key === person && m.roles.includes(role.id));
  return {
    type: "role",
    role,
    has,
    run: () =>
      void app.attempt("Couldn't change the role", () =>
        backend.giveRole(server.id, person, role.id, !has()),
      ),
  };
}

/** `server` and `pane` are where the menu was opened, by default the active pane. */
export function personMenu(
  event: MouseEvent,
  key: string,
  server: Server | null = app.server,
  pane: Pane = app.pane,
) {
  const name = app.nameOf(key, server);
  const member = server?.members.find((m) => m.key === key);
  // The owner sees them below, where they can change them.
  const roles = server && !server.owner ? rolesOf(server, member) : [];
  const items: MenuItem[] = [{ type: "profile", key, name, roles }];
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
  if (!mine && member && pane.mention && server === pane.server && !server?.peer) {
    items.push(
      action("Mention", "at", () => {
        app.drawer = false;
        pane.mention?.(member);
      }),
    );
  }
  items.push(action("Copy ID", "copy", () => void copy("ID", key)));
  if (server?.owner && member) {
    const remove = () => (app.dialog = { kind: "remove-member", server: server.id, person: key });
    if (server.roles.length) {
      items.push({ type: "line" }, ...server.roles.map((role) => roleTick(server, key, role)));
    }
    if (!mine) {
      items.push(
        { type: "line" },
        action(`Remove from ${server.name}`, "user-minus", remove, true),
      );
    }
  }
  openMenu(event, name, items);
}

/** For a screen that we watch. Its volume button only opens the slider, `below` itself. */
export function screenMenu(event: MouseEvent, id: string, owner: string, below = false) {
  const items: MenuItem[] = [{ type: "volume", key: owner, of: "screen" }];
  if (!below) {
    if (popouts.has(id)) items.push(action("Bring back", "pop-out", () => popouts.close(id)));
    else if (canPopOut)
      items.push(action("Open in new window", "pop-out", () => popouts.open(id, owner)));
    items.push(action("Stop watching", "eye-off", () => call.unwatch(id)));
  }
  openMenu(event, `${app.nameOf(owner, app.callServer)}'s screen`, items, below);
}
