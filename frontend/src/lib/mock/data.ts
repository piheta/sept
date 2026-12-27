import type {
  Channel,
  ChannelKind,
  Me,
  Member,
  Message,
  Participant,
  Profile,
  Server,
  State,
} from "../types";

const MINUTE = 60_000;
const now = Date.now();

const key = (name: string) => `${name}-${"k3yMat3rial9Zq".repeat(3)}`.slice(0, 43);

export const people = Object.fromEntries(
  [
    "piheta",
    "zydar",
    "magnus",
    "Ola N",
    "ingrid",
    "tomasz",
    "bex",
    "Kaja",
    "jonas_h",
    "Wiktoria",
    "sindre",
    "Liv",
  ].map((name) => [name, { key: key(name), name }]),
) as Record<string, { key: string; name: string }>;

/** Addresses of the pictures in profiles, by id. */
export const pictures = new Map<string, string>();

// An icon for one of the servers: a moon on the night sky.
pictures.set(
  "owls-icon",
  "data:image/svg+xml," +
    encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#24305e"/><circle cx="12" cy="14" r="1.5" fill="#fff"/><circle cx="50" cy="48" r="1" fill="#fff"/><circle cx="20" cy="50" r="1" fill="#fff"/><path d="M40 14a18 18 0 1 0 12 30A15 15 0 0 1 40 14Z" fill="#f5d77a"/></svg>`,
    ),
);

const drawn = (id: string, width: number, height: number, inside: string) => {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${width} ${height}">${inside}</svg>`;
  pictures.set(id, `data:image/svg+xml,${encodeURIComponent(svg)}`);
  return id;
};

const profiles: Record<string, Partial<Profile>> = {
  zydar: {
    picture: drawn(
      "zydar-face",
      40,
      40,
      `<rect width="40" height="40" fill="#f2b84b"/><circle cx="14" cy="17" r="3"/><circle cx="26" cy="17" r="3"/><path d="M11 25q9 8 18 0" fill="none" stroke="#000" stroke-width="2.5" stroke-linecap="round"/>`,
    ),
    background: drawn(
      "zydar-wall",
      90,
      30,
      `<rect width="90" height="30" fill="#24304a"/><path d="M0 30 22 8l14 14L56 2l34 28z" fill="#3d5a80"/>`,
    ),
    about:
      "Writes the _networking_ bits. Trondheim, mostly awake after 22.\nhttps://example.org/zydar",
  },
  ingrid: { about: "ask me about sourdough :YEP:" },
  bex: {
    about: Array.from({ length: 24 }, (_, i) => `line ${i + 1}`).join("\n"),
  },
};

const profile = (name: string): Profile => ({
  picture: "",
  background: "",
  about: "",
  ...profiles[name],
});

const mode = new URLSearchParams(location.search).get("mock");
const fresh = mode === "welcome" || mode === "empty";

export const me: Me = {
  ...people.piheta,
  device: people.piheta.key,
  profile: profile("piheta"),
  devices: [
    { key: people.piheta.key, name: "MacBook", by: "" },
    { key: "pc", name: "Desktop", by: people.piheta.key },
    { key: "laptop", name: "Old laptop", by: "pc" },
  ].slice(0, fresh ? 1 : 3),
  removed: mode === "removed",
};

let counter = 0;
export const newId = () => `m${String(++counter).padStart(6, "0")}`;

export function message(
  channel: string,
  who: string,
  sentAt: number,
  text: string,
  extra: Partial<Message> = {},
): Message {
  const { key, name } = people[who];
  return {
    id: newId(),
    channel,
    key,
    name,
    sentAt,
    edited: false,
    pending: false,
    text,
    reply: null,
    reactions: [],
    files: [],
    ...extra,
  };
}

const channel = (
  id: string,
  name: string,
  kind: ChannelKind,
  unread = 0,
  mentions = 0,
): Channel => ({
  id,
  name,
  kind,
  unread,
  mentions,
});

const member = (name: string, online = true, owner = false): Member => ({
  ...people[name],
  profile: profile(name),
  online,
  owner,
});

function person(
  name: string,
  opts: { muted?: boolean; deafened?: boolean; screens?: number; camera?: boolean } = {},
): Participant {
  const id = `s-${name}`;
  return {
    session: id,
    key: people[name].key,
    device: people[name].key,
    muted: !!opts.muted || !!opts.deafened,
    deafened: !!opts.deafened,
    view: "",
    shares: [
      { id: `${id}-mic`, kind: "mic" },
      ...Array.from({ length: opts.screens ?? 0 }, (_, i) => ({
        id: `${id}-screen${i}`,
        kind: "screen" as const,
      })),
      ...(opts.camera ? [{ id: `${id}-camera`, kind: "camera" as const }] : []),
    ],
  };
}

export const messages = new Map<string, Message[]>();

/** Contents of shared files by id. Anything else counts as gone from the node. */
export const files = new Map<string, Blob | Promise<Blob>>();

function history(channel: string, count: number, until: number): Message[] {
  const cast = ["zydar", "magnus", "piheta", "ingrid", "tomasz", "bex"];
  const lines = [
    "anyone around tonight?",
    "pushed a fix for the footer height thing",
    "it only happens when the window is narrower than the sidebar",
    "ok that's odd, can't reproduce it here",
    "I'll have a look after dinner",
    "same on linux btw",
    "try deleting `frontend/dist` and building again",
    "that worked, thanks",
    "what's the ping like from Trondheim?",
    "around 18 ms, sometimes 25",
    ":YEP:",
    "can someone test the new build on windows",
    "downloading now",
    "works, but the title bar looks a bit thick",
    "that's just windows",
  ];
  return Array.from({ length: count }, (_, i) => {
    const who = cast[Math.floor(i / 2 + ((i * 7) % 5)) % cast.length];
    return message(channel, who, until - (count - i) * 23 * MINUTE, lines[(i * 11) % lines.length]);
  });
}

const general = history("general", 320, now - 9 * 60 * MINUTE);
const reactors = (...names: string[]) => names.map((n) => people[n].key);
const a = message(
  "general",
  "zydar",
  now - 190 * MINUTE,
  "morning. screen sharing dropped for me twice yesterday, anyone else?",
);
const b = message("general", "magnus", now - 187 * MINUTE, "once, right when Ola joined", {
  reply: { id: a.id, key: a.key, name: a.name, text: a.text },
});
const c = message(
  "general",
  "piheta",
  now - 184 * MINUTE,
  "found it. we were asking for a keyframe on every lost packet, so one bad connection made it worse for everybody:\n\n```go\nif time.Since(t.lastKeyframe) < 500*time.Millisecond {\n\treturn nil\n}\nt.lastKeyframe = time.Now()\nreturn t.requestKeyframe()\n```\nshould be fine now, please update",
  {
    edited: true,
    reactions: [
      { emote: "🎉", keys: reactors("zydar", "magnus", "ingrid") },
      { emote: "KEKW", keys: reactors("bex") },
    ],
  },
);
general.push(
  a,
  b,
  c,
  message("general", "zydar", now - 182 * MINUTE, "nice, updating"),
  message("general", "zydar", now - 181 * MINUTE, ":POGGERS:"),
  message(
    "general",
    "ingrid",
    now - 95 * MINUTE,
    `plan for tonight:\n- **20:00** everyone in Lounge\n- tomasz shows the level editor\n- bex shares the _second_ screen with the test results\n\n@[piheta](${people.piheta.key}) can you bring the node log?`,
    { reactions: [{ emote: "👍", keys: reactors("piheta", "tomasz", "bex", "zydar") }] },
  ),
  message(
    "general",
    "piheta",
    now - 93 * MINUTE,
    "yes, it's here already https://example.org/logs/2026-12-19.txt",
  ),
  message(
    "general",
    "tomasz",
    now - 40 * MINUTE,
    "> should be fine now, please update\nconfirmed, two hours without a drop",
  ),
  message("general", "bex", now - 22 * MINUTE, "spoiler for the results: ||all green||"),
  message("general", "bex", now - 21 * MINUTE, ":peepoClap: :peepoClap: :peepoClap:"),
  message("general", "magnus", now - 6 * MINUTE, "joining in five"),
  message("general", "zydar", now - 3 * MINUTE, "already in, three screens up"),
);

/** Something that looks like a screenshot. */
function picture(width: number, height: number): Promise<Blob> {
  const canvas = Object.assign(document.createElement("canvas"), { width, height });
  const g = canvas.getContext("2d")!;
  const sky = g.createLinearGradient(0, 0, width, height);
  sky.addColorStop(0, "#1d3557");
  sky.addColorStop(1, "#e07a5f");
  g.fillStyle = sky;
  g.fillRect(0, 0, width, height);
  g.fillStyle = "rgb(15 23 42 / 0.75)";
  g.fillRect(width * 0.12, height * 0.14, width * 0.76, height * 0.72);
  g.fillStyle = "rgb(255 255 255 / 0.65)";
  for (let i = 0; i < 12; i++)
    g.fillRect(width * 0.16, height * (0.2 + i * 0.05), width * (0.2 + ((i * 7) % 11) / 22), 8);
  return new Promise((resolve) => canvas.toBlob((blob) => resolve(blob!)));
}

/** Two seconds of a quiet tone. */
function sound(): Blob {
  const rate = 8000;
  const samples = Int16Array.from({ length: 2 * rate }, (_, i) => 900 * Math.sin(i / 4));
  const header = new DataView(new ArrayBuffer(44));
  const text = (at: number, value: string) =>
    [...value].forEach((c, i) => header.setUint8(at + i, c.charCodeAt(0)));
  text(0, "RIFF");
  header.setUint32(4, 36 + samples.byteLength, true);
  text(8, "WAVEfmt ");
  header.setUint32(16, 16, true);
  header.setUint16(20, 1, true);
  header.setUint16(22, 1, true);
  header.setUint32(24, rate, true);
  header.setUint32(28, 2 * rate, true);
  header.setUint16(32, 2, true);
  header.setUint16(34, 16, true);
  text(36, "data");
  header.setUint32(40, samples.byteLength, true);
  return new Blob([header, samples], { type: "audio/wav" });
}

files.set("layout", picture(1600, 1000));
files.set("phone", picture(700, 1300));
files.set("take", sound());

const file = (id: string, name: string, type: string, size: number, width = 0, height = 0) => ({
  id,
  name,
  type,
  size,
  width,
  height,
});

general.push(
  message("general", "ingrid", now - 2 * MINUTE, "how it looks here", {
    files: [
      file("layout", "new layout.png", "image/png", 412_000, 1600, 1000),
      file("phone", "narrow.png", "image/png", 188_000, 700, 1300),
    ],
  }),
  message("general", "ingrid", now - 2 * MINUTE + 1000, "", {
    files: [
      file("take", "take 3.wav", "audio/wav", 32_044),
      file("gone", "recording of the whole evening.mp4", "video/mp4", 96_400_000, 1920, 1080),
      file("gone", "sept-windows.zip", "application/zip", 10_200_000),
    ],
  }),
);
messages.set("general", general);
messages.set("dev", [
  message("dev", "magnus", now - 300 * MINUTE, "the sidebar should remember its width, right?"),
  message(
    "dev",
    "piheta",
    now - 298 * MINUTE,
    "it does now, and it still snaps when you drag it below the threshold",
  ),
  message(
    "dev",
    "tomasz",
    now - 30 * MINUTE,
    "1. build the node\n2. start two clients\n3. share from both",
  ),
  message(
    "dev",
    "tomasz",
    now - 29 * MINUTE,
    `got it working on my side too, @[piheta](${people.piheta.key}) have a look when you can`,
  ),
  message(
    "dev",
    "ingrid",
    now - 12 * MINUTE,
    "`SEPT_DATA` lets you run several at once, very handy",
  ),
]);
messages.set("music", []);
messages.set("owls-lobby", [
  message("owls-lobby", "Wiktoria", now - 26 * 60 * MINUTE, "who's up for a late one on friday"),
  message("owls-lobby", "sindre", now - 25 * 60 * MINUTE, "me, after 22"),
  message("owls-lobby", "Liv", now - 50 * MINUTE, "bringing snacks 🍿"),
]);
messages.set("off-general", [
  message(
    "off-general",
    "jonas_h",
    now - 49 * 60 * MINUTE,
    "moving the node to a new machine this weekend, expect some downtime",
  ),
  message("off-general", "piheta", now - 48 * 60 * MINUTE, "no problem, shout when it's back"),
  message("off-general", "piheta", now - 8 * MINUTE, "is it back?", { pending: true }),
]);
messages.set("fresh-general", []);

type Plain = Omit<
  Server,
  "peer" | "request" | "asks" | "latest" | "icon" | "refused" | "out" | "removed"
> & {
  icon?: string;
};

const servers: Server[] = (<Plain[]>[
  {
    id: "lab",
    name: "The Lab",
    node: "node.thelab.example:7378",
    owner: true,
    online: true,
    channels: [
      channel("general", "general", "text"),
      channel("dev", "dev", "text", 3, 1),
      channel("music", "music", "text"),
      channel("lounge", "Lounge", "voice"),
      channel("focus", "Focus room", "voice"),
    ],
    members: [
      member("piheta", true, true),
      ...["zydar", "magnus", "Ola N", "ingrid", "tomasz", "bex", "Kaja", "jonas_h", "Wiktoria"].map(
        (n) => member(n),
      ),
      member("sindre", false),
      member("Liv", false),
    ],
    calls: [
      {
        channel: "lounge",
        participants: [
          person("zydar", { screens: 1 }),
          person("tomasz", { screens: 1 }),
          person("bex", { screens: 1, muted: true }),
          person("magnus", { camera: true }),
          person("Ola N", { muted: true }),
          person("ingrid", { camera: true }),
          person("Kaja", { deafened: true }),
          person("jonas_h"),
          person("Wiktoria"),
        ],
      },
    ],
  },
  {
    id: "owls",
    name: "Night Owls",
    icon: "owls-icon",
    node: "owls.example:7378",
    owner: false,
    online: true,
    channels: [
      channel("owls-lobby", "lobby", "text", 12, 0),
      channel("owls-voice", "Campfire", "voice"),
    ],
    members: [
      member("Wiktoria", true, true),
      member("piheta"),
      member("sindre", false),
      member("Liv"),
    ],
    calls: [
      { channel: "owls-voice", participants: [person("Liv", { screens: 1 }), person("Wiktoria")] },
    ],
  },
  {
    id: "offline",
    name: "Oslo Devs",
    node: "10.0.4.12:7378",
    owner: false,
    online: false,
    channels: [channel("off-general", "general", "text"), channel("off-voice", "Voice", "voice")],
    members: [member("jonas_h", false, true), member("piheta", false), member("Kaja", false)],
    calls: [],
  },
  {
    id: "fresh",
    name: "Brettspill",
    node: "localhost:7378",
    owner: true,
    online: true,
    channels: [
      channel("fresh-general", "general", "text"),
      channel("fresh-voice", "Voice", "voice"),
    ],
    members: [member("piheta", true, true)],
    calls: [],
  },
]).map((s) => ({
  ...s,
  icon: s.icon ?? "",
  peer: "",
  request: false,
  asks: "",
  latest: 0,
  refused: "",
  out: "",
  removed: [],
}));

/** A private chat with someone, with messages in a channel of the same id. */
export function chat(id: string, who: string, request = false, unread = 0): Server {
  return {
    id,
    name: "",
    peer: people[who].key,
    request,
    asks: "",
    latest: messages.get(id)?.at(-1)?.sentAt ?? 0,
    icon: "",
    node: "node.thelab.example:7378",
    owner: false,
    online: true,
    refused: "",
    out: "",
    channels: [{ id, name: "", kind: "text", unread, mentions: 0 }],
    members: who === "piheta" ? [member(who)] : [member("piheta"), member(who, who !== "sindre")],
    removed: [],
    calls: [],
  };
}

messages.set("chat-zydar", [
  message("chat-zydar", "zydar", now - 41 * MINUTE, "did you try the new build on the mac?"),
  message("chat-zydar", "piheta", now - 39 * MINUTE, "yes, dragging works again"),
  message("chat-zydar", "zydar", now - 3 * MINUTE, "nice, then I'll send it to the others"),
  message("chat-zydar", "zydar", now - 2 * MINUTE, "or do you want to look at the notes first?"),
]);
messages.set("chat-liv", [
  message(
    "chat-liv",
    "Liv",
    now - 6 * MINUTE,
    "hi! are you the one who runs the node for Night Owls?",
  ),
]);
messages.set("chat-sindre", [
  message("chat-sindre", "sindre", now - 30 * 60 * MINUTE, "thanks for the invite"),
  message("chat-sindre", "piheta", now - 29 * 60 * MINUTE, "any time"),
]);
const chats = [
  chat("chat-zydar", "zydar", false, 2),
  chat("chat-liv", "Liv", true, 1),
  chat("chat-sindre", "sindre"),
];

export const state: State = {
  me: mode === "welcome" ? null : me,
  servers: fresh ? [] : [...servers, ...chats],
  nodes: fresh ? [] : ["localhost:7378", "node.thelab.example:7378"],
  official: ["node-se-1.sept.chat:7378"],
  onlyOwn: false,
};
export const broken = mode === "broken";
