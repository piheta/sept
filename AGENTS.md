# Working on Sept

Notes for coding agents, and for people, who change Sept. The README is for
users and node hosts. This file covers how the app is developed, tested and
released, and what to keep in mind while doing it.

## Ground rules

- **Branch.** Work happens on `main`, and releases are tagged there. `legacy-2`
  holds the earlier peer-to-peer version, and `legacy` the C++ proof of
  concept.
- **Commit and push only when the maintainer asks.** Commit titles are one plain
  sentence in the imperative, such as "Add private messages" or "Move the window
  ourselves on macOS 27". The body says why, and what changes for the people who
  use it.
- **The repository is public.** Before every push, search the staged diff for:
  - node access tokens (the part of a node address before `~`)
  - the update signing key
  - home or public IP addresses
  - tunnel URLs
  - personal email addresses
  Placeholders such as `203.0.113.7` and `sept.example.com` are fine.
- **No backwards compatibility until version 1.** Assume that everyone has the newest version,
  apps and nodes alike. Prefer clean code: change the protocol, the formats and the database
  when that makes it simpler, and take out what only served older versions.
  - What people have comes along: who they are, their servers and their messages. A new version
    changes the database at its first start. The one before doesn't have to open it afterwards.
  - Raise `proto.Version` and `proto.Oldest` with every change that older apps or nodes can't
    follow. That includes what everyone has to agree on: which links of a list of devices
    count, which of two keys, and what an entry's id is. Nodes and apps turn away whatever has
    a lower `Version`. An app that is too old says so, and calls `App.TooOld`.
  - Release notes say who has to update.
- **Look and feel.** Keep the original minimal, translucent design:
  - one sidebar with three icon tabs (people, servers, settings)
  - a search field and folding lists
  - then the chat and the composer

  The design is inspired by Discord, and a little by Slack, but keeps this
  layout: no server rail on the left and no member list next to a chat. New
  features find a place inside it. Private messages, for example, made each
  person in the People tab the chat with them, with no separate list of chats.
  What a server has besides its channels is on its page. The house beside its name opens that,
  and so does its picture above a chat. A click on the name only folds the channels.

  The sidebar is there or it isn't, and there is no small one (`lib/sidebar.svelte.ts`). A click on
  the grip at its edge hides it, and so does pulling it narrow. While it's hidden, the outline of
  the panel beside it has a nub, to click or to pull the sidebar out by (`Edge.svelte`, and
  `main.nub` in `app.css`, which draws that panel again around it). It never comes out because the
  pointer is near. A search brings it out over the chat, until something is chosen, and the grip
  keeps it then. The buttons of a Mac's window are on the sidebar, so they go with it
  (`ShowButtons`).

  Fields for a day, a time or one of a few things are our own (`DayField`, `TimeField` and
  `Choice`). Those of the system look different everywhere.

  Only a Mac's window lets something show through. Windows and Linux have a plain colour, which
  is in `main.go` and in `app.css`. On Windows the page draws the title bar (`TitleBar.svelte`), as
  Windows 10 can't colour its own. Each dialog has one more of it, because nothing outside of a
  dialog can be clicked. What begins at the top edge of the window starts at `--bar`.
- **Writing.** Comments, UI text, docs and release notes use short sentences and
  plain words. Error messages say what happened in words a person can act on,
  in lower case without a full stop, such as "you can't write to yourself".

## Layout

| Path | What it is |
|------|------------|
| `main.go`, `windowdrag_*.go`, `webview_*.go` | Starts Wails and the window. Since macOS 27 the window is moved by our own code, see below. Writing Tools, the Siri button and trackpad pressure are turned off in the page |
| `internal/app` | All app logic, without UI. Wails binds the exported methods of `App` for the page, and events go out with `emit` |
| `internal/desktop` | Sept outside its window: notifications, the number on the icon, the menu bar or tray, starting at login, windows for chats, and those that the page opens for screens |
| `internal/store` | The app's SQLite database. The schema is in `schema.sql`, and migrations are in `prepare` |
| `internal/proto` | Frames between apps and nodes |
| `internal/client` | Keeps an app connected to a node |
| `internal/node`, `cmd/node` | The node: relays sealed frames, keeps a backlog for people who are offline, forwards calls |
| `internal/sfu` | Call forwarding on the node |
| `internal/identity` | This device's keys, to sign with and to open what was sealed for it, lists of someone's devices, and the 12 words |
| `internal/invite` | Invites, the codes that lead to them, and every key derived from a server's secret |
| `internal/update`, `cmd/release` | Updating the app, and signing what it updates to |
| `frontend/e2e` | Tests that play whole calls, see below |
| `frontend/src` | Svelte 5 page. `lib/types.ts` mirrors the Go types, `lib/backend.ts` maps the bindings, `lib/mock` is the demo backend |
| `frontend/emotes` | The drawings of the moving emotes. `cd frontend && node emotes/render.mjs [name]` makes the WebP files in `src/assets/emotes` from them, and needs `img2webp`. Moving emotes don't ship as SVG: the Mac's web view keeps moving them out of sight, and draws them wrongly when two sizes are on the page. Still ones do |
| `build/` | Wails build files per platform. `build/version.sh` stamps a release's version into them. `appicon.svg` is the icon (`internal/desktop/icons` has its bubble for the menu bar at 48 px and the tray at 64 px, to render the same way): render it in a browser to the 1024 px `appicon.png` (ImageMagick draws it wrong), and the build makes the macOS and Windows icons from that. `cmd/dmg` makes the macOS disk image. `darwin/dmg-background.svg` is behind its icons: render it at twice its size to the `.png`, with 144 dpi. `darwin/dmg-disk.svg` is the disk's own icon: render it to a 1024 px picture, and make the `.icns` with `iconutil` |
| `.github/workflows` | `go.yml` runs the tests, `release.yml` builds releases, `codeql.yml` scans |
| `docs/` | The website, which GitHub Pages serves from this folder on `main`. `preview.jpg` is what links to it show |
| `guide/` | The pages that the README links to, and its pictures. They aren't in `docs/`, which would put them on the website as plain text |
| `frontend/readme` | Makes the film and the pictures in the README from the demo page: `cd frontend && node readme/film.mjs`. `site.mjs` makes the website's. They need `ffmpeg`, `nvim`, `cwebp` and `webpmux`, and the footage that `guide/pictures/README.md` lists. Make them again when the app looks different |

## How it works, briefly

- **Identity.** There are no accounts. Each device creates an Ed25519 key pair, which never
  leaves it, and a person is a list of devices. Who you are is an id that stays for good. It
  comes from your 12 words, if you saved some. Otherwise it's the public key of your first
  device, also when that is gone. Names can repeat; ids can't.
  - Any device on the list (`identity.List`) adds others and removes them. Each change is
    signed, and nobody else decides who belongs to a person: everyone works out the same
    list from the same changes. `list.go` has the rules, and says which attack each is for.
  - A device signs entries (`Entry.Device`), and the store finds out whose it is
    (`Entry.Author`). Everything but the log goes by the person.
  - Each device shows its list in every server, as the `device` part of its profile, with a
    key to seal something for it (`internal/store/devices.go`). That can come after its other
    entries, or say that some don't count. Then `settleFor` changes what these devices wrote in the
    server's tables. After a new key, or if it's about the owner or us, `settle` makes all of them again.
    What doesn't count stays in the log without a `person`, as it may count again.
  - The table `links` keeps everything that anyone said about someone's devices, if they signed it. A
    list is always worked out from that. It only takes what devices said that were ever on it, and
    not more of each than counts. So nobody can fill up a list, or make it slow.
  - That still takes a moment, and anyone can say something new as often as they like. So what came in
    together is worked out once, and everyone has some of our time in each server. Whoever used that up
    waits for a turn (`internal/app/turns.go`). Until then it's as if we hadn't heard what they said, and
    they have no say (`person`). Never go by the old list for them. What needs everything, such as writing
    in a server whose owner has to wait, takes the turns first (`hurry`).
  - A list is only for the server that it was heard in. Otherwise a server's owner could
    say in others which devices are someone's.
- **Words** (`internal/identity/words.go`, `internal/app/words.go`) show that someone is still
  the same person after they lost all their devices:
  - The setup shows them once, and Sept forgets them. The settings must never show them or
    make new ones, or a thief could do that on a stolen device.
  - A key that signs (ML-DSA) comes from them, and the id from that. So it can't be replaced.
    How words, key and id belong together can never change, and tests have examples of it.
  - They only add devices, and count more than any device: what they add can remove others at
    once, and those from before can't remove it. That goes by the date, so the setup signs with
    the first one there is. Each use makes the list longer, by 7 KB in everyone's copy, so they
    work ten times. The setup is one of them.
  - They bring nothing else back, and no node knows of them. Friends send new invites. When a
    friend's app hears of the new device in a server, it tells it about their private chat
    (`cameBack`). Another device that still has the notes does the same with those. What only
    the lost devices had is gone.
- **Servers.** A server starts with a secret, and its id comes from that for good. The
  owner can replace the secret. `invite.Derive(secret, owner)` gives, from the one in use:
  - the room id the node knows it by
  - the keys that seal entries (ChaCha20-Poly1305)
  - the keys for calls

  Everything in a server is an entry: messages, edits, reactions, profiles,
  channels. Each entry is signed by the device it's from, never changed, and stored by
  every member. What it says is its `content`, and only a hash of that is signed. So
  everyone can drop it a month after it was deleted or replaced (`Store.Sweep`), and
  members still have the same entries. What is large or private belongs in there, and
  what decides how an entry counts doesn't.

  Entries that change the server itself (channels, name, node, key, icon, background,
  description, channel order, roles) count when the owner wrote them. For all but the node, the
  key and the roles, a role can allow it, too. The last five are `part` entries. Only pictures
  (someone's picture, a server's icon, and the background of either) may carry data or files,
  because only they are checked. Other parts are text, and apps keep the ones they don't know
  without applying them.
- **Roles** (`internal/store/roles.go`, `internal/app/roles.go`, and `lib/roles.ts` in the page).
  The owner makes them and gives them to people:
  - One `part` entry has all roles, in their order, and who has which. The newest counts.
  - The table `parts` has everything that was ever said about a server, by whom, and the right
    that it `needs`. What holds now is the view `now`: the newest of each part that `counts`.
    That is early in the table's key. So queries ask for `counts = 1`, and what doesn't count is
    never in the way.
  - What someone changes for everyone counts by what they may do now, and so does what they write in a
    channel. What stays once they may not is on a list, see below. `weigh` works out what counts of
    the changes. Whatever shows messages reads the view `shown`, which has those that count.
  - What we change gets a date after what counts there about the same (`date`). So the owner can
    always change it back, whatever the clocks of others say.
  - What doesn't count is refused if we write it (`counts`), and no news if others did. So the
    app needs no checks of its own. The page only leaves out what someone can't do.
- **What stays** (`internal/store/keep.go`). The date of an entry is what its device says. So it can't
  tell what someone did before they lost a role, or were removed, from what they sign after that. An
  app only refuses what is more than a day ahead. Whoever ends someone's say has their app list what
  stays, in `keep` entries:
  - Before the owner changes roles, that's what others did with theirs. Before someone changes who
    can write in a channel, it's the messages there.
  - Once a device is out, it's what that wrote, and once the owner removed a person, what they wrote.
    When that list is complete, nothing else of theirs counts. Until then the rest goes by the date. A
    list from before says nothing, so the removal gets a date after that one (`newKey`, `LastOf`).
  - No list is on another one. So those of a stolen device end with the one about it. Whoever makes that
    one first lists again what counts by then, so that nothing else changes.
  - What an app doesn't have by then is gone for everyone. So it only makes a list if it lacks nothing. It
    can't know that while it's new, or once the node lost something or gave it up before the app got it
    (`proto.Backlog.Gone`). Then it goes by someone who says that they lack nothing. Where nobody can say so,
    as the node lost all it had, every device in there has to have no more than it does, and after a week
    anyone will do (`agreed`). A new device only goes by another one of ours at first, as others could lie.
  - Until then, removing a device or a person works, but the list about them waits (`server.whole`). So do the
    roles of whoever is removed, as taking those comes with a list, too. Other changes to roles, and to who
    can write, have to wait (`ready`) if someone may lose something by them (`takes`). A new device that
    hasn't met anyone makes no new keys either.
  - Whoever brings a server to another room only leaves the old one once the node has word of that there
    (`relocate`), and so gets everything that the others wrote before they read it. Whoever was off then finds
    all of it in the new room, but maybe nobody to ask. So there is word of that as well (`vouch`).
  - After the computer slept, it takes a moment until the app notices that it isn't connected any more. So all
    of this needs an answer of the node from the last minute (`connected`).
- **Late messages.** In their own name, someone with a changed app can still choose a date. Nobody can tell
  that from what others wrote without a connection. So each app goes by what it saw itself:
  - Every two minutes it notes when it had everything (`remember`). If something comes in later that is
    from more than an hour before that, or from more than an hour ahead, it keeps when that was (`cameAt`).
  - Such a message is shown where it came in, with "from" and its date. What the page calls `sentAt` is
    where a message is shown, and `messages.place` in the database. "Edited" also goes by when it came.
  - Everything else goes by the date, or apps would disagree on what counts. Ours still fits what others
    wrote if our clock was set back by days (`date`).
- **A server's page** (`ServerPage.svelte`) has what everyone can add to:
  - A pin is a `part` entry with the message's id in its name. The last one to pin the message
    or take it off counts.
  - A plan is a message in the channel `plans`, which no list of channels has, with JSON as its
    text (`internal/store/plans.go`). So whoever made it can change it or take it back, as with
    any message, and a reaction says who is coming. It goes from the page after its last day.
- **New keys** (`internal/store/key.go`, `internal/app/key.go`) are how the owner
  removes someone (`App.NewKey`). The page never says "key". Someone whom a newer one no longer
  lists as removed can come back with a new invite, but the page doesn't offer that:
  - `s.ID` never changes, and is for entries, files and the page. Everything for a node
    uses `s.keys.Room()`. The two are the same until the first new key.
  - A `key` entry has the new secret for each device of each member, sealed for it, and lists
    who is removed. It deletes what a removed person has. So it counts only from the owner,
    and only for people it names: whoever just got no copy keeps everything. That is anyone
    whose app hasn't shown yet what to seal it with, or who isn't in the list of members.
    They need a new invite. There is room for 150 devices, and ten of each person. Those
    who came first count, so invented people can only take the room of whoever joins later.
  - When a member removes a device, that still has the secret. So the owner's app makes a new
    key by itself (`renewSoon`).
  - `List.KnownBy` says which date counts for what a device signed that is gone now. It could have
    written any.
  - Friends can hear of two devices that remove each other in different orders, or of two people
    who say that a device is theirs. `Links` in the newest key settles that for everyone in the
    server.
  - The owner's app leaves the entry in every room that the server left, in place of
    everything else there (`Send.Alone`), and again every day for 180 days
    (`left_rooms`). Until someone who comes back there has read it, their app answers
    nobody, because a stranger may be waiting.
  - Two devices of the owner can each change the key or the node before they hear of the other. So
    they also leave word where only those can be who heard of one of the two (`Store.leave`).
    - Of two keys with the same number the first counts. If only the other one removed someone,
      they got the first, so the owner's app makes one more without them (`forgotten`).
  - Invites, and everything else that brings a server along, go through `Store.Take`, which
    checks the key.
- **Invites** (`internal/app/invites.go`):
  - A link only has a code, and the address of a node unless that is the official one. The
    invite waits there for a week, sealed, in a box (`proto.Box`) that the code leads to and
    opens. What an invite needs goes into the box, so that links stay short.
  - The code is a hash of the invite. So nobody can put another one behind a link, not even
    the node together with someone who has the link.
  - A box is filled once, and only the login that did can end it. Each device has one of its own
    for each server (`Identity.For`), and so finds the links that it made.
  - After a new key, a link only gets someone as far as the note that they need a new one.
    After a move, it leads to the old room, and from there to the new one.
  - In a chat, an invite shows as a card (`InviteCard.svelte`), and as "server invite" where there
    is no room for one. What it says is in the box, with a small picture of the server.
  - A node sees who asks it for an invite, and when. So the app asks by itself only if the invite is
    on the node of the server or private chat that it was written in, and by its own address of that
    (`usual`). Everywhere else it takes a click, also in a profile, and on a node of our own.
  - It asks once for each invite, when its card is on screen, and each node for three at a time.
  - A card only shows what is in the box. Nothing of that counts before someone clicks on **Join**.
    **Open** only opens the server.
  - An invite that names another node than the owner's entry about a move isn't valid
    (`NamesItsNode`). So people join on the node that the card shows.
- **Nodes** pass sealed entries on and keep them up to 30 days for members who
  are offline, or shorter if it's full. They can't read them. When the node is
  missing something, members fill the gap from each other by comparing digests. A
  node uses one port, 7378, for TCP and UDP.
- **The official node** is `publicNodes` in `internal/app/nodes.go`, with the pin of
  its key and no token (`-open`). New servers go there when someone has no node of
  their own, or when none of theirs works. Servers keep its address, so its name and
  key have to outlive every release that names it. Go tests never use it.
- **Calls** go through the node's SFU. The page encrypts sound and video again,
  with keys from `App.CallJoin`, so the node can't see or hear them. Before that, it puts a copy
  of older sound into each packet (RED), which fills gaps without asking anyone. The node keeps
  the last whole picture of each screen and camera, sealed, until the next one comes or its owner
  leaves the call. Whoever begins to watch gets that first, unless it's too old (`keepFor`). It also
  tells them what the numbers in a picture mean (`internal/sfu/colours.go`), or colours come out
  wrong. No canvas shows that on a Mac: it reads other colours than the screen gets. What gets lost of
  a picture on the way to the node, it asks for itself (`askForLost`). People
  choose which screens they receive. While the pointer is on one, it comes as well (`glance`),
  so that it's there at the click. That is watching like any other: should the app ever show who
  watches, it has to go by whom the node sends pictures to. Its sound only comes with a click.
  Cameras come by themselves, but only while their
  tile is on screen. A camera is never turned on without a click, and its track
  stops before anything else when it's turned off or the call ends. Each app says
  which cameras it shows large (`View` in `proto.Status`), and people send theirs
  only as sharp as that needs.
- **Deafened.** The node sends no sound to whoever is deafened (`internal/sfu/ears.go`), and pictures go on.
  It stops the sound before it tells the others, and lets it through again only after it told them. So nobody
  is heard by someone whom they see as deafened.
  - It numbers the packets anew, without a gap. Otherwise a browser takes the pause for a loss, and keeps
    voices back for longer from then on.
  - The first three packets after that are left out, as each has a copy of sound from before.
- **Slow lines.** Whatever waits in someone's line holds up voices, and what doesn't fit in takes
  them with it. So nothing of a picture may wait there:
  - Browsers tell the node many times a second which packets of pictures arrived when. From that it
    knows how fast a line is and what is still in it (`internal/sfu/line.go`). Pictures wait at the
    node while there is too much (`way.go`). Voices never wait.
  - A line that is always full doesn't tell how long a packet takes when it's empty. So every five
    seconds, pictures wait there until it is. Otherwise voices come later and later.
  - Pictures that are more than two seconds late are dropped, and it goes on with a full one. If
    that happens again soon, the node says which screen or camera takes the most room (`call-slow`).
  - The app then asks for smaller cameras (`Most` in `proto.Status`). If that isn't enough, it gives
    that one up (`#giveUp` in `lib/call.svelte.ts`).
  - After a minute it tries the next larger size (`#tryLarger`). If voices take longer then, or get
    lost, it goes back at once and waits four times as long. If others have the same trouble, it waits
    for at least ten minutes, as they would suffer, too. It doesn't give up on it: the node only
    guesses that they share a line. Making one camera large always asks for all of it.
  - The node says the same if too much gets lost for some seconds: a quarter of someone's pictures if
    most of the others have to wait, and a third if they don't, as in some lines nothing can wait.
    Less than that can be chance, however fast the line is, and it wouldn't help to send less.
  - The node's own line can be too slow for everyone in a call, mostly at someone's home. So whoever
    has that trouble gets smaller cameras, but only one after the other gives something up
    (`CallSlow.Turn`), as that can be enough for all.
  - While only voices go out, a browser takes its line for a slow one, and begins a game small. Once the
    line turns out to be fast, the game gets its full size (`#enlarge`). Not before: on a slow line
    that would be a few large pictures in place of many small ones.
  - Whoever films sends a second, smaller picture (`KindSmall`) only while someone's line needs one
    and others need more. Layers in one picture would be simpler, but the Mac's web view can't.
- **Pictures of screens** (`internal/app/still.go`, `STILL` in `lib/picture.ts`) are for members who
  aren't in the call, and show in a card in the sidebar. In the call they show blurred, until someone
  watches the screen itself. Whoever shares makes a small one when the screen begins, and another
  every five minutes. The node keeps the newest of each screen in memory, sealed, and gives it to
  members who ask.
  - Nothing that someone outside the call does may make a newer one come. Otherwise a changed
    app could follow the screen without anyone in the call seeing that. So only the clock of
    whoever shares counts, and no question ever reaches them. After a lost connection their
    app gives the node the same picture again.
  - Never use the whole picture that the node keeps for those who begin to watch. It's sharp, and
    always new.
  - All are filled up to the same size, or that would tell the node how much is on a screen.
- **Screens in their own window** (`lib/popouts.svelte.ts`, `internal/desktop/popout_*.go`). The page
  opens these with `window.open`, and not Wails, so that they share its memory. They show the
  same stream, without receiving or decoding it again. Sound, tips and menus stay in the main
  window. Our own code makes the window, as Wails has no way for that. WebView2 doesn't
  give such windows our files, so they get the styles as text. WebKitGTK can't open any, and
  the button is hidden there. Our own screens have none either, as they would show themselves.
  `lib/popout.ts` has the rules for when one stays or closes.
  - They are on top of everything else, also of other apps, until someone turns that off with the pin.
    That goes for all of them, and the page remembers it. While one fills the screen, none is on top.
  - They have no title bar, and the picture moves them. On a Mac, one on top never takes the keyboard
    from another app. That can't be changed for a window that is there already, so all are of the
    kind that can do both. WebKit ignores the pointer in such a window, so our code tells the page.
    How far on top they are is one line in `settle`.
  - By itself WebView2 opens a window with a title bar and an address, which can't be taken off. So
    `popout_windows.go` answers the page with a web view in a window of Wails (`NativeContent`). That view
    has to come from the environment of the main page, or the two share nothing. Wails keeps this to
    itself, so `pageIn` gets it by reflection, and `webview_windows.go` calls WebView2. Should a newer
    Wails change that, a test fails, and people get the window of WebView2. No test on GitHub opens these
    windows, and Wails calls `NativeContent` experimental. So try them by hand after each update of Wails.
  - There the page tells the app when to move or resize the window (`MovePopout`), and may have to fill
    it a second time, once the window has got its view.
  - The window keeps the shape of its picture. A Mac does that by itself. On Windows our code corrects each
    size that someone drags it to (`resized`), and any that it gets in another way (`settle`). The page
    says when the picture has another shape (`ShapePopouts`).
- **Chats in their own window** (`internal/desktop/chats.go`, `lib/windows.svelte.ts`). A channel or a
  chat that is dragged out of the main window gets one, or by its menu. Unlike that of a screen, it's a
  window of Wails with the whole page in it, and `own` (`lib/own.ts`) is the chat in its address:
  - What belongs to all of Sept stays with the main window: the call, updates, the number on the icon,
    new devices and the layout. So ask for `own` before a page does anything of that kind. What opens
    something else (`App.open`, search, settings) goes to the main window.
  - The main window can show the same chat. Each page marks as read what someone looks at. Only the
    main one tells about new messages, or that would happen twice, and it leaves out what someone
    looks at in a window of its own (`ChatInFront`). A notification's click goes to that window.
  - What someone writes goes along when the window opens, through `passed/` in the page's storage, which
    all windows share. After that each window has its own text. When the window closes, its text goes
    after what the main one has, on a new line. Files can't go either way: with some, the text stays
    in the main window, and a window that has some asks before it closes (`HoldChat`).
  - It has no title bar on a Mac and on Windows (`handle`). The chat's header moves it, with all but its
    buttons, and has the X that closes it. So the picture is no button there. A dialog covers the header,
    and brings a strip with the X along (`TitleBar.svelte`). Linux draws a title bar of its own.
  - These windows don't come back after Sept quits, but the text does, in the main window. An update doesn't
    restart Sept while one is open. Closing one never ends the call.
- **Corners** (`corners_windows.go`, and `round` in `app.css`). Windows 11 rounds those of windows, and Windows
  10 doesn't. So there each page asks the app first (`RoundCorners`), which makes its window see-through, and
  then draws round ones. Until then, and wherever that fails, the window is a dark one with square corners.
  It is that again while its page is gone after a crash (`whenPageFails`), or nobody would see it.
  - Everything that reaches a corner has to be in `#app`, which cuts it off. Only a dialog isn't: its
    backdrop and its title bar go by `--corner`.
  - Don't use `BackgroundTypeTransparent` for that: such a window can be invisible without a graphics card.
- **Private chats** (`internal/app/chats.go`):
  - A chat is a server with two members and the single channel `chat`. Its id comes from
    both people's ids. Whoever starts it makes its first key, and either can make the next
    one. Their app does so by itself when they remove a device. Chats from 0.8 keep their id.
  - Whoever clicks on a name starts a chat, which nobody else hears of while it's empty. It
    makes room for the other person's, should they write first (`Store.unheard`).
  - The first message "knocks" on the other person through a server they share, with a sealed
    invite, and for each of their devices the code that opens it. It arrives there as a request.
  - Should the two ever end up with different keys, a knock brings them together again. An
    app sends one when it sees a device of the other person in a server, but not in the chat
    (`reachOut`). It looks for that soon after anyone comes or goes (`renewSoon`), and goes by
    the chat's own list, as it has nothing to seal the knock with for other devices.
  - A knock names the chat's node. The app connects by itself only to a node it
    uses anyway: one of its own, the official one, or that of a server the two share. A
    request on any other node connects only once it is accepted or answered.
  - `addressFor` picks the address to connect to. Never store its result in the
    chat: a chat's node goes into knocks, and an address can hold a token that
    the other person doesn't have.
  - If both start a chat on different nodes, it moves to the one whose address
    comes first. For someone who doesn't use that node, the chat stays where it is
    and `Offer` holds the other node, until they agree to it.
  - A chat with yourself holds notes. Until there is a second device it has no node (its link
    never connects), and `store.Append` doesn't mark its entries as unsent, so nothing of it
    leaves the device. Its files stay in the files folder.
- **Several devices** (`internal/app/link.go` and `own.go`):
  - A device that someone has shows a code, and they enter it on the new one. Both meet in a
    room that only the code leads to, and on both sides someone has to agree. A code is only
    ever typed in or scanned: never make a link of it, or a stranger could send one.
  - The new device gets an invite to the notes, and everything else from there. It has to be
    new. Two people can't become one.
  - Devices keep in step through the notes, with `part` entries: how to get to a server or
    chat, that someone left it, what a device is called, and their name. The newest of each
    type counts, and every device brings itself in line with them (`inStep`). Pictures and the
    text about someone need none, as every server shows them.
  - The list in our notes is ours (`Store.Own`), and goes from there to every server. Only
    someone whom their words brought back learns it from servers, until their notes are on a node.
    A device from before may only hear there that it was removed (`relisted`).
  - `App.RemoveDevices` makes new keys for the notes, the chats and the servers that are ours.
    A removed device locks itself once it hears of that, and deletes nothing: a thief may have
    removed it.
  - Whoever writes has read what came before, on all devices. Apart from that, unread messages
    aren't in step yet, and neither are what is muted, the order of servers and nodes.
  - A call is on one device. Joining it on another ends it on the first.
  - **Delete everything** only leaves a mark in the data folder. The next start deletes, before
    anything has the data open.
- **Outside the window** (`internal/desktop`, and `lib/desktop.svelte.ts` in the page):
  - Closing the window hides it and leaves the call. Everything else runs on, such as
    comparing with other members every two minutes.
  - The page decides what is worth a notification, because it knows what is muted and
    what someone looks at. With the window in front there is only a sound, and the marks
    in the sidebar.
  - Without a tray nobody could see or end a hidden Sept, so closing quits there. Plain
    GNOME has none.
  - Wails ends the whole app when its notifications can't start, as in a Mac program
    outside an app bundle, like the one of the whole-call tests. So we start them ourselves
    and go on without.
  - The number on the icon is for the Mac's Dock, the Windows taskbar, and docks on Linux
    that know Unity's signal. A closed window has no taskbar button, so the tray icon
    gets a dot on Windows and Linux.
  - At login, Windows and Linux start Sept with `-background`. A Mac can't pass that, and
    says it in the Apple event that opens the app. An update passes it on all of them, to
    open Sept without its window. On a Mac, Sept then starts without its icon in the Dock,
    and adds it later. Otherwise macOS would bring it to the front.
- **Updates** (`internal/update`). Nobody waits for one, and nobody has to click.
  - Releases carry an `update.json` signed with an Ed25519 key that only the maintainer
    has. An app only takes a file that is in there, and only a version newer than itself.
    It checks both again right before it installs the file.
  - An app looks every hour, and soon after the computer wakes up. It downloads the newest
    version to `update` in the data folder. Only one ever waits there. When a newer one
    comes out, it takes the place of the one that waits.
  - After the download, the app unpacks the new version next to itself and runs it with
    `-try`. The new version has to say its number, and to trust the manifest it came with.
    Otherwise it is left out. So changing the key takes a release that trusts both keys,
    signed with the old one. `Trusted` knows only one so far. On a Mac,
    `LSMinimumSystemVersion` has to fit as well.
  - The two trade places when Sept quits (`Finish`), or at the next start if it never got
    to quit (`Begin`). That is a single step on macOS and Linux. Windows needs several, so
    the app stays in place until the new one can be moved.
  - Sept restarts by itself when its window has been closed for ten minutes, there is no
    call and no file on its way, and the page has nothing unsaved. The page keeps drafts.
    What else someone could lose there has to say so with `writing` in `drafts.svelte.ts`.
  - A new version is on trial until its page has been up for ten seconds. The version
    before stays next to it until then, in a hidden `.sept-…` folder. If the new one ends
    without that, the next start brings the old one back, and leaves the new one out until
    someone clicks **Check now** or there is a newer one. After a restart, the old version
    watches the new one (`-watch`) and opens it again if it ends early. Then it goes
    back, unless someone quit the new one or has opened Sept again.
  - One Sept at a time uses the data (`Alone`, and the file `lock` among them). The lock of
    Wails only passes a second start on to the first. It opens as soon as Sept begins to
    quit, while it still writes and installs, and there is none on Linux without a session
    bus.
  - An app that can't open its data, or that ended early at its last two starts, looks for
    a newer version before it goes on (`Rescue`), for two minutes at most. A start counts
    as early until the page has been up for ten seconds or someone quits.
  - `main.go` must keep `-try` and `-watch`, and do as little as possible before `Begin`: a
    crash there can't always be undone.
  - `Begin` must not look into the app's folder unless an update left something there. If
    that is Documents or Downloads, macOS asks about it before the window appears.
  - At its first start a new version says so for five seconds (`UpdateButton.svelte`), and leads to
    https://sept.chat/release-notes. The time only runs while someone is at the window, as Sept
    often restarts without anyone there.
  - `Updates.Check` looks at once, also for a version that failed here. When a node refuses
    an app for its age, call `Refused`, which leaves that one out.

## Everyday commands

You need Go (see `go.mod`), [Bun](https://bun.sh), and
`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`.

```bash
wails3 dev                       # the app with live reload
wails3 task test                 # what CI runs: vet, go test -short -race, svelte-check, bun test
wails3 task e2e                  # whole calls in headless browsers, which CI runs too
go test -race ./...              # every Go test, including the slow ones
gofmt -l . && go vet ./...
cd frontend && bun run check     # svelte-check, which fails on warnings too
cd frontend && bun test
cd frontend && bunx prettier --check src tests e2e   # --write to fix
```

There is no ESLint configuration: Prettier and svelte-check are the checks.

**After you change an exported method of `App`**, regenerate the bindings with
`wails3 task common:generate:bindings`. Then add the method to:
- `frontend/src/lib/backend.ts`
- the `Backend` interface in `types.ts`
- the mock backend in `lib/mock/backend.ts`

`frontend/bindings` is ignored by git and rebuilt by every build.

**Several copies at once:** `SEPT_DATA=<dir>` gives a copy its own database and
files. It also keeps tests away from the maintainer's real data, which on
macOS is in `~/Library/Application Support/Sept`.

**A local node:** `go run ./cmd/node -data <dir> -port <port>`. On a local
network apps don't require TLS, so `127.0.0.1:<port>` is a valid node address.

## Testing

Test what you changed at the level where it can break. The Go tests cover the
protocol and the logic. The demo page covers the UI. End-to-end runs with real
apps cover the two together, which neither of the others sees.

### Go

`internal/app` tests run real apps against real in-process nodes, using helpers
in `app_test.go`:
- `startNode(t, token)` and `startApp(t, name)`
- `joinBy(t, host, guest, server)`
- `eventually(t, what, ok)` for anything that crosses the network. Leave `resyncEvery` at the app's
  two minutes, unless a test is about that: any less hides what only comes right by comparing
- `a.shutdown()` and `a.start()` to take someone offline and back. After
  `shutdown` the embedded `*App` is nil, so read keys before it.

`chats_test.go` is a compact example. Behaviour between apps belongs there,
not in mocks. Always run with `-race`.

`internal/sfu`'s `TestTenPeopleThreeScreens` measures throughput. It can fail
when it runs alongside all the other packages; run it alone before concluding
anything.

`internal/update`'s `TestSeptItself` lets the real app update itself in the tray of a
Windows computer. It only runs on GitHub, as the job `update`, because it needs the page
and ends every `sept.exe`.

### The page on invented data

Use this for anything visual, without Go:
1. Run `cd frontend && bunx vite --port 9331`.
2. Open `http://localhost:9331/?mock`.

Other states: `?mock=welcome`, `empty`, `removed` and `broken`. A browser that says it's on
Windows gets the title bar from there. In the console,
`mock.incoming(server, channel, who, text, from)` plays someone else writing, late if it has a date,
`mock.filming(who, on)` turns someone's camera on or off,
`mock.asking(name)` plays the other device while **Add a device** is open, and
`mock.updating({...})` plays an update, such as `{ next: "0.2.0", stage: "ready" }`.

Take screenshots with Playwright's headless Chromium:
- Use sizes 1000×640, 700×512, 400×300 and 1600×1000.
- A Mac's window is translucent, so add a coloured background behind the page
  (`page.addStyleTag`), or it looks black.
- Look at every screenshot before saying the UI works.

The demo page doesn't load Wails' own script, which takes part in some things, such
as dropping files. Test those in the real app.

### Whole calls

`wails3 task e2e` plays calls the way people have them: `frontend/e2e/calls.ts` has
the tests, and `world.ts` starts a node, an app for each person and their pages. It
checks who hears whom after decrypting, that pictures move, that calls survive a node's
restart and go over TCP without UDP, and that no page logs an error. Add a test there
when a call breaks in a way that the others didn't catch, and see it fail without the fix.

- For one test, build with the task once, and then run
  `cd frontend && bunx playwright test -g "close up"`. After a change, build again.
- A failed test leaves a recording and the logs of the node and the apps in
  `frontend/test-results`. On GitHub that's the file `calls` of the run. Open the
  recording with `bunx playwright show-trace <trace.zip>`.
- Playwright brings its own browser: `bunx playwright install --only-shell chromium`.
- `world.device(owner, name)` adds a second device to those of whoever made the server.
- `world.person(name, { line: true })` gives someone a line of their own to the node.
  Its `loss` and `speed` make it a bad one, also in the middle of a call.
- It can't tell how a call sounds, and it knows nothing of real microphones or the web
  views of Windows and macOS. Try those by hand.

`wails3 task e2e-windows` does the same for the windows of Windows (`frontend/e2e/windows.ts`): it opens
the app itself there, moves the real pointer, and keeps pictures of the screen in `bin/pictures`. So don't
use the computer meanwhile.

### End to end by hand, with real apps and a real node

For what isn't covered above. The helpers in `frontend/e2e/world.ts` do most of this.

With the `server` build tag, Wails serves the page over HTTP and opens no
window. A headless browser can then use the real app.

1. Build the page, the app without a window, and the node:

   ```bash
   wails3 task common:build:frontend
   go build -tags server,production -o /tmp/sept-ui .
   go build -o /tmp/sept-node ./cmd/node
   ```
2. Start the node with `-port <p> -data <dir>`.
3. Start each person with their own `SEPT_DATA=<dir>` and `WAILS_SERVER_PORT=<port>`.
4. Drive each page with Playwright, the way a person would, through roles and
   labels. Setting up looks like this:
   - Alice: click **Skip**, enter a name, click **Continue**, and **Skip** the words.
   - Alice: add `127.0.0.1:<p>` under Settings → **Connection**, or the server ends
     up on the official node. Then **Create a server**.
   - Copy the `sept://join/…` invite from the dialog.
   - Bob: **I have an invite**, then paste it.
   - A second device: turn on **Only use my nodes** under Settings → **Connection** before
     **Add a device**, or the two meet on the official node.
5. To test offline delivery, stop one app, act in the other, then start the
   first again with the same `SEPT_DATA`.
6. Keep everything in a temporary directory, and stop every process you started.

For calls:
- Start Chromium with `--use-fake-ui-for-media-stream` and
  `--use-fake-device-for-media-stream`.
- Run a second person in WebKit to catch differences between engines.
- To see that video arrives, count frames with `getVideoPlaybackQuality()`.
- WebKit doesn't have those flags. Replace `getUserMedia` in its page before
  anything else runs, so that it can't open the real microphone or camera.

### On the maintainer's Mac

The maintainer uses the Mac while tests run, so tests must not get in their way:
- **No sound.** Start Chromium with `--mute-audio`. Play test audio at a volume
  nobody can hear.
- **No windows** unless nothing else can check the same thing. A window takes
  the keyboard while someone is typing, and that also makes the results uneven.
- **No system prompts.** WebKit asks for the keychain each time a newly built,
  unsigned binary copies a `CryptoKey`, for example with `postMessage`. Pass raw
  key bytes to workers instead.

The maintainer's Mac runs macOS 27, and GitHub's Mac runners are older.

Notifications need an app bundle there, and macOS asks once whether to allow them. Only
try them in a test copy that the maintainer knows about, and keep it out of `/tmp`: macOS
refuses apps in there without asking anyone.

On macOS 27:
- `performWindowDragWithEvent:` does nothing, so `windowdrag_darwin.go` moves
  the window itself (only on 27 and later).
- macOS resizes only within a point or two of an edge. Our code also resizes from
  presses up to 6 points from an edge, or 14 from a top corner, so that a near
  miss doesn't move the window.

Synthetic pointer tests are unreliable there. For window or input behaviour,
ask the maintainer to try it by hand instead of moving their pointer:
1. Build a separately named copy with its own bundle id and `SEPT_DATA`, so it
   can't touch the installed app or its data.
2. Make the thing to test visible in that copy, for example with coloured
   strips.
3. Ask the maintainer to try it.

## The website

`docs/index.html` is the site at https://sept.chat, and `docs/release-notes.html` says what's
new in each version. Each is one file with no build step. GitHub Pages publishes them
whenever `main` is pushed, and `docs/CNAME` gives them their domain. Preview them with
`python3 -m http.server -d docs 9335`.

The domain is registered at Cloudflare. Its records point at `piheta.github.io`
and stay DNS only (grey cloud): proxied, Cloudflare would rewrite the page's
scripts and GitHub couldn't renew its certificate.

- The download button links to `releases/latest/download/<file>`, so release
  files have to keep their names. Push a link to a new file only once a release
  that has it is published.
- `docs/release-notes.html` is https://sept.chat/release-notes. The app opens that address
  after an update, so it can never change. GitHub finds the file without its `.html`, and
  Python's server doesn't.
- `cd frontend && node readme/site.mjs` makes the films, the pictures and `preview.jpg` from
  the demo page, like the README's. With `film`, `small`, `pictures` or `preview` it only makes
  those. What shines through the windows is the scene at the top of the page.
- `film.mp4` is for wide windows and `film-small.mp4` for phones. Each begins with the picture
  that stands in for it, `film.webp` or `film-small.webp`, and goes round without a cut. The
  script says when each part begins. That goes into `data-at` and `data-small` under the film,
  and when the call begins into `data-again` and `data-again-small`.
- Safari wants films from a server that can send parts of a file. GitHub's can, and Python's
  can't. So a film that doesn't play in a preview may still be fine.
- Keep its tone plain: say what Sept does and what it doesn't do yet, without
  comparing it to other apps by name.

## Releases

A version only exists in a release. Builds without `VERSION` never update. A tag with a
suffix, such as `v1.2.3-rc.1`, becomes a prerelease that apps leave alone.

Apps install a release by themselves within hours, so look at it well before you publish
it. To stop a bad one, mark the release before it as the latest again
(`gh release edit vX.Y.Z --latest`). Apps that haven't installed it yet drop it at their next
check. Those that have it need a newer version. If the bad one raised `proto.Oldest`, its nodes
refuse the apps before it, so nodes have to go back as well:
`gh workflow run latest.yml -f tag=vX.Y.Z`, with the same version. But going back behind 0.8
undoes removals: apps up to 0.7 give the server's history to people who were removed. Once
someone was, a fixed release is better than going back.

1. **Check that everything passes** on `main`: CI, the full Go tests and the
   page's checks. Then push.
2. **Tag and push:**

   ```bash
   git tag -a vX.Y.Z -m "Sept X.Y.Z: <what's new>"
   git push origin vX.Y.Z
   ```
3. **Wait for `release.yml`** (`gh run watch <id> --exit-status`). It builds:
   - macOS (universal): `sept-macos-unsigned.zip`, which step 6 makes the other two of
   - Windows and Linux, amd64 and arm64 (`.exe`, `.deb`, `.tar.gz`)
   - the node binaries and the image `ghcr.io/piheta/sept-node:X.Y.Z`

   It attests where every file came from, and opens the app on Windows, Linux
   and macOS to take a screenshot of it. The result is a draft release, made
   without any keys.
4. **Look at the screenshots** before publishing:
   `gh run download <id> -p 'screen-*' -D <dir>`.
5. **Write the notes** and set them with `gh release edit vX.Y.Z --notes-file <file>`.
   - Use two parts, "The app:" and "Nodes:".
   - Write plain sentences about what people will notice.
   - Say who needs to update for what.
   - End with the install link,
     `https://github.com/piheta/sept/tree/vX.Y.Z#install`.
6. **Publish:** `wails3 task publish TAG=vX.Y.Z`. This:
   - checks the attestations
   - signs the Mac app and lets Apple check it (`build/darwin/sign.sh`), which takes a few
     minutes. That gives a `.dmg` for people, and a `.zip` that installed apps update from
   - signs `update.json` with the key in `~/.config/sept-release/update-key`
   - asks the signed app whether it runs, uploads all three, and marks the release as latest

   Never print, copy or commit that key. If it's lost, installed apps can no
   longer update. The certificate and the login for Apple are in the keychain of the
   maintainer's Mac, and stay out of GitHub: Apple can take a stolen certificate back, and
   then no signed Sept opens any more.

   `latest.yml` then makes the node's image `latest`. The official node and others take
   that by themselves, and can turn older apps away, so it has to come after the update.
   If it fails, start it again: `gh workflow run latest.yml -f tag=vX.Y.Z`.
7. **Check that an older app finds the update:** start `internal/update` posing
   as the previous version, and let it download and verify the release. For a
   few minutes after publishing, GitHub's `releases/latest` link can still
   serve the previous release. If the check finds nothing, wait and try again.
   Apps do the same an hour later.
8. **Update the nodes.** The official one does it by itself. For others, install the new
   `sept-node` from the release, or pull the new image, and restart it. The address and
   token stay the same. Then check that a call goes through it, over UDP and over TCP.
9. **Say on the website what's new.** In `docs/release-notes.html`, copy one of the blocks to the
   top, with one short sentence for each thing that people notice. The website goes online with
   every push of `main`. So push nothing in `docs/` before the release that it describes is
   published, but do it soon after: updated apps open that page.

Releases up to 0.8.0 had no certificate for macOS, which warned about them, and took each
version for another program: it asked for the microphone, the camera and the screen again
after an update. The app runs with Apple's hardened runtime now. What it may use has to be
in `build/darwin/sept.entitlements`, or it fails without a question. Builds of our own don't
have that, so try such things with a signed copy. There is no certificate for Windows, which
still warns the first time. The README explains what to do.
