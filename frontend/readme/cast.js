// The people and the evening that the README's film and pictures show. film.mjs adds this to
// the end of src/lib/mock/data.ts while it films, so it can use everything in there.
//
// Everyone is invented: friends who write a small game together and meet to play. The people
// on camera are actors, so they write nothing here, and nobody has a real face as a profile
// picture.

for (const name of ["mika", "tess", "ravi", "emil", "lea", "jonas", "sanna", "theo", "ida"])
  people[name] = { key: key(name), name };
people.nora = Object.assign(people.piheta, { key: key("nora"), name: "nora" });

const show = (id, file = `${id}.jpg`) => {
  pictures.set(id, `/film/${file}`);
  return id;
};
// emil and theo never changed theirs.
for (const name of ["nora", "mika", "tess", "ravi", "lea", "jonas", "sanna", "ida"])
  profiles[name] = { picture: show(name, `face-${name}.png`) };
Object.assign(me, people.nora, {
  device: people.nora.key,
  profile: profile("nora"),
  devices: [{ key: people.nora.key, name: "MacBook", by: "" }],
});

const ago = (minutes) => now - minutes * MINUTE;
const likes = (emote, ...names) => ({ emote, keys: reactors(...names) });
const answer = ({ id, key, name, text }) => ({ id, key, name, text });

files.set("lan", fetch("/film/lan.jpg").then((r) => r.blob()));
const sleep = message("general", "ravi", ago(41), "should I bring a mattress?");
const pin = message(
  "general",
  "ravi",
  ago(26 * 60),
  "to the cabin: left after the red barn, key is under the blue pot",
);
messages.set("general", [
  pin,
  message("general", "tess", ago(26 * 60 + 40), "who's driving to the LAN next friday? I have room for three"),
  message("general", "ravi", ago(26 * 60 + 31), "me please"),
  message("general", "mika", ago(26 * 60 + 12), "I can take the others"),
  message("general", "tess", ago(74), "new build is up, landing works now", {
    reactions: [likes("🚀", "mika", "ravi", "nora"), likes("❤️", "ida")],
  }),
  message("general", "nora", ago(72), "nice, I'll try it tonight"),
  sleep,
  message("general", "mika", ago(40), "no, there are beds for everyone", { reply: answer(sleep) }),
  message("general", "tess", ago(38), "my brother's LAN in the same cabin, 2007", {
    files: [file("lan", "lan.jpg", "image/jpeg", 412_000, 1280, 600)],
    reactions: [likes("😍", "mika", "sanna", "ravi", "theo")],
  }),
  message(
    "general",
    "ida",
    ago(9),
    "mika is doing the packing list in Lounge, tell him what you can bring",
    { reactions: [likes("👍", "ravi", "sanna", "tess", "theo")] },
  ),
]);
messages.set("builds", [message("builds", "tess", ago(75), "build 41")]);
messages.set("bugs", [message("bugs", "ravi", ago(200), "no sound after a restart")]);
messages.set("owls", [message("owls", "theo", ago(500), "anyone up?")]);

files.set("keyboard", fetch("/film/keyboard.jpg").then((r) => r.blob()));
messages.set("chat-tess", [
  message("chat-tess", "nora", ago(1520), "did the keyboard come?"),
  message("chat-tess", "tess", ago(1512), "yes, just now", {
    files: [file("keyboard", "keyboard.jpg", "image/jpeg", 168_000, 960, 400)],
    reactions: [likes("😍", "nora")],
  }),
  message("chat-tess", "nora", ago(1509), "nice, which switches?"),
  message("chat-tess", "tess", ago(1507), "brown, not too loud"),
]);
messages.set("chat-ravi", [message("chat-ravi", "ravi", ago(3000), "thanks for the lift!")]);
messages.set("notes", [message("notes", "nora", ago(3000), "LAN: headset, long cable, sleeping bag")]);

const all = ["nora", "mika", "tess", "ravi", "emil", "lea", "jonas", "sanna", "theo", "ida"];
state.servers = [
  {
    id: "off",
    name: "Off by One",
    icon: show("icon", "face-icon.png"),
    background: show("banner"),
    about: "we make a flying game",
    since: Date.UTC(2026, 8, 20),
    plans: [
      {
        id: "playtest",
        key: people.mika.key,
        name: "Playtest",
        start: new Date(`${day(3)}T18:00`).toISOString(),
        end: "",
        channel: "lounge",
        going: reactors("mika", "ida", "nora", "tess"),
      },
      {
        id: "lan",
        key: people.tess.key,
        name: "LAN at the cabin",
        start: day(8),
        end: day(10),
        channel: "",
        going: reactors("tess", "mika", "ravi", "ida", "theo"),
      },
    ],
    pinned: [pin],
    node: "obo.example:7378",
    owner: true,
    online: true,
    channels: [
      channel("general", "general", "text"),
      channel("builds", "builds", "text"),
      channel("bugs", "bug-reports", "text", 2),
      channel("lounge", "Lounge", "voice"),
      channel("quiet", "Quiet room", "voice"),
    ],
    roles: [
      admin,
      { id: "devs", name: "Devs", colour: "blue", can: ["channels"] },
      { id: "testers", name: "Testers", colour: "green", can: [] },
    ],
    members: [
      member("nora", true, true, "admin"),
      member("tess", true, false, "admin"),
      member("mika", true, false, "devs"),
      member("ida", true, false, "devs"),
      member("emil", true, false, "devs"),
      member("ravi", true, false, "testers"),
      member("sanna", true, false, "testers"),
      ...["lea", "jonas"].map((n) => member(n)),
      member("theo", false),
    ],
    calls: [
      {
        channel: "lounge",
        participants: [
          person("ravi", { screens: 1 }),
          person("mika", { screens: 1 }),
          person("emil", { screens: 1, camera: true }),
          person("lea", { camera: true }),
          person("jonas", { camera: true }),
        ],
      },
    ],
  },
  {
    id: "owls",
    name: "Night Owls",
    icon: "",
    since: Date.UTC(2026, 10, 3),
    node: "node.example.com:7378",
    owner: false,
    online: true,
    channels: [channel("owls", "lobby", "text", 4), channel("owls-voice", "Campfire", "voice")],
    roles: [admin],
    members: all.slice(0, 8).map((n, i) => member(n, i % 3 > 0, n === "sanna")),
    calls: [{ channel: "owls-voice", participants: [person("sanna"), person("ida")] }],
  },
].map((s) => ({ ...structuredClone(bare), ...s }));
state.servers.push(chat("chat-ravi", "ravi"), chat("chat-tess", "tess"), chat("notes", "piheta"));
state.nodes = ["obo.example:7378"];
