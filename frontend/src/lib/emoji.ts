export interface Emoji {
  char: string;
  name: string;
}

const groups: [string, string][] = [
  [
    "Smileys",
    "😀 grinning,😄 smile happy,😁 beaming grin,😆 laughing,😅 sweat smile,😂 joy tears,🤣 rofl,🙂 slight smile,🙃 upside down,😉 wink,😊 blush,😇 innocent halo,🥰 adore hearts,😍 heart eyes,🤩 star struck,😘 kiss,😋 yum,😛 tongue,😜 wink tongue,🤪 zany,🤗 hug,🤭 oops,🤫 shush,🤔 thinking,🫡 salute,🤨 raised eyebrow,😐 neutral,😑 expressionless,😶 no mouth,😏 smirk,😒 unamused,🙄 eye roll,😬 grimace,🤥 lying,😌 relieved,😔 pensive sad,😪 sleepy,😴 sleeping,😷 mask,🤒 fever,🤕 hurt,🤢 nauseated,🤮 vomit,🥵 hot,🥶 cold,🥴 woozy,😵 dizzy,🤯 mind blown,🤠 cowboy,🥳 party,😎 cool sunglasses,🤓 nerd,🧐 monocle,😕 confused,😟 worried,🙁 frown,😮 surprised,😳 flushed,🥺 pleading,😨 fearful,😰 anxious,😢 cry,😭 sob,😱 scream,😖 confounded,😞 disappointed,😩 weary,😫 tired,🥱 yawn,😤 huff,😡 angry rage,🤬 swearing,😈 devil,💀 skull dead,💩 poop,🤡 clown,👻 ghost,👽 alien,🤖 robot,🫠 melting,🫣 peeking",
  ],
  [
    "People",
    "👍 thumbs up yes,👎 thumbs down no,👌 ok,✌️ peace,🤞 fingers crossed,🤟 love you,🤘 rock,🤙 call me,👈 left,👉 right,👆 up,👇 down,☝️ point up,✋ raised hand,👋 wave hello,🤝 handshake,👏 clap,🙌 raised hands,🫶 heart hands,🙏 pray thanks,💪 muscle strong,🧠 brain,👀 eyes look,👁️ eye,🫵 you,🤦 facepalm,🤷 shrug,🙋 raising hand,🏃 running,🚶 walking,🧑‍💻 developer coder,🕵️ detective,🥷 ninja,🧙 wizard",
  ],
  [
    "Nature",
    "🐶 dog,🐱 cat,🐭 mouse,🐰 rabbit,🦊 fox,🐻 bear,🐼 panda,🐨 koala,🐯 tiger,🦁 lion,🐮 cow,🐷 pig,🐸 frog,🐵 monkey,🙈 see no evil,🙉 hear no evil,🙊 speak no evil,🐔 chicken,🐧 penguin,🦆 duck,🦉 owl,🐺 wolf,🐴 horse,🦄 unicorn,🐝 bee,🐛 bug,🦋 butterfly,🐌 snail,🐢 turtle,🐍 snake,🐙 octopus,🦀 crab,🐳 whale,🐬 dolphin,🐟 fish,🌵 cactus,🌲 evergreen tree,🌳 tree,🌴 palm,🌱 seedling,🍀 clover luck,🍁 maple leaf,🍄 mushroom,🌸 blossom,🌹 rose,🌻 sunflower,🌍 earth,🌙 moon,⭐ star,🌟 glowing star,⚡ lightning fast,🔥 fire,🌈 rainbow,☀️ sun,☁️ cloud,🌧️ rain,❄️ snow,🌊 wave",
  ],
  [
    "Food",
    "🍎 apple,🍌 banana,🍉 watermelon,🍓 strawberry,🍒 cherry,🍑 peach,🍍 pineapple,🥑 avocado,🍆 eggplant,🥔 potato,🌽 corn,🌶️ chili hot,🍞 bread,🥐 croissant,🧀 cheese,🥓 bacon,🍔 burger,🍟 fries,🍕 pizza,🌭 hotdog,🌮 taco,🌯 burrito,🍝 spaghetti pasta,🍜 ramen noodles,🍣 sushi,🍦 ice cream,🍩 donut,🍪 cookie,🎂 birthday cake,🍫 chocolate,🍿 popcorn,☕ coffee,🍵 tea,🧃 juice,🥤 soda,🍺 beer,🍻 cheers,🍷 wine,🥃 whisky,🍸 cocktail",
  ],
  [
    "Activities",
    "⚽ football soccer,🏀 basketball,🏈 american football,🎾 tennis,🏐 volleyball,🎱 pool,🏓 ping pong,🥊 boxing,⛷️ ski,🏂 snowboard,🏋️ lifting gym,🚴 cycling,🏆 trophy win,🥇 first gold,🥈 second silver,🥉 third bronze,🎮 game controller,🕹️ joystick,🎲 dice,♟️ chess,🧩 puzzle,🎯 target bullseye,🎨 art,🎬 film,🎤 microphone sing,🎧 headphones,🎸 guitar,🎹 piano,🥁 drum,🎉 tada celebrate,🎊 confetti,🎁 gift,🎈 balloon",
  ],
  [
    "Objects",
    "💻 laptop,🖥️ desktop computer,⌨️ keyboard,🖱️ mouse,📱 phone,🔋 battery,🔌 plug,💡 idea bulb,🔧 wrench fix,🔨 hammer,⚙️ gear,🧰 toolbox,🧪 test tube,🔬 microscope,🔭 telescope,📷 camera,📺 tv,⏰ alarm,⏳ hourglass waiting,💰 money,💎 gem,🔑 key,🔒 lock,🔓 unlock,📦 package ship,📎 paperclip,📌 pin,📝 memo note,📅 calendar,📈 chart up,📉 chart down,📚 books,✂️ scissors,🗑️ trash,🚗 car,🚲 bike,✈️ plane,🚀 rocket launch,🏠 house home,🏔️ mountain",
  ],
  [
    "Symbols",
    "❤️ heart love,🧡 orange heart,💛 yellow heart,💚 green heart,💙 blue heart,💜 purple heart,🖤 black heart,🤍 white heart,💔 broken heart,💯 hundred,✅ check done,☑️ ballot check,❌ cross no,❓ question,❗ exclamation,⚠️ warning,🚫 prohibited,♻️ recycle,➕ plus,➖ minus,➡️ arrow right,⬅️ arrow left,⬆️ arrow up,⬇️ arrow down,🔁 repeat,🔔 bell,🔕 mute bell,💤 zzz sleep,💬 speech,💭 thought,🆗 ok button,🆕 new,🔴 red circle,🟢 green circle,🔵 blue circle,🏁 finish,🚩 red flag",
  ],
];

export const emojiGroups: { name: string; items: Emoji[] }[] = groups.map(([name, list]) => ({
  name,
  items: list.split(",").map((entry) => {
    const space = entry.indexOf(" ");
    return { char: entry.slice(0, space), name: entry.slice(space + 1) };
  }),
}));

export const allEmoji = emojiGroups.flatMap((g) => g.items);
