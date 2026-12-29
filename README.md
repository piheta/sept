# Sept /ʂɛpt/
[![Tests](https://img.shields.io/github/actions/workflow/status/piheta/sept/go.yml?logo=github&label=tests)](https://github.com/piheta/sept/actions/workflows/go.yml)
[![License: GPL v3](https://img.shields.io/badge/License-GPL%20v3-blue.svg)](https://www.gnu.org/licenses/gpl-3.0)

A more private messenger for a group of friends: servers with text and voice
channels, calls with cameras and shared screens, and private messages. There are
no accounts, your messages are kept on your own devices, and the node that
relays them can't read them.

Website and download: [sept.chat](https://sept.chat)

![Sept, with a chat and a call side by side](docs/preview.jpg)

## Install

Get the newest version from [sept.chat](https://sept.chat), which picks the file for
your system, or from the [releases](https://github.com/piheta/sept/releases/latest):

| System | File |
|--------|------|
| macOS 13 or later | `sept-macos.dmg`: open it and drag Sept to Applications |
| Windows 10 or later | `sept-windows-amd64.exe`: put it where you want to keep it, as there is no installer |
| Ubuntu 24.04, Debian 13 or later | `sept-linux-amd64.deb` |
| Other Linux with GTK 4 and WebKitGTK 6 | `sept-linux-amd64.tar.gz`, which is only the program. It doesn't start on Ubuntu, which wants a profile for it that the `.deb` has |

There are `arm64` files for Windows and Linux too. Microsoft doesn't know the makers
of Sept, so **Windows** says the first time that it protected your PC. Click
**More info**, then **Run anyway**.

From then on, Sept keeps itself up to date. It looks for a new version every hour,
downloads it in the background and checks that we signed it. The new version starts
the next time you open Sept. If its window is closed and you aren't in a call, Sept
restarts by itself. Only the `.deb` has to be updated by hand.

## How it works

- **Servers** have text and voice channels. You join one with an invite link, which
  works for a week. The link only has a code in it. The server's secret key waits on
  the node until then, sealed in a way that takes the code to open it. There are no
  accounts to register: you are a key that is created on your device. Click on the
  house beside a server's name to see its members, plans and pinned messages. The owner
  can give it pictures and a description, and drag its channels into the order everyone
  sees.
- **Roles** let others do that, too: change the server's page, add and change channels, or
  delete what someone else wrote. The owner makes them, and gives them to people on the
  server's page. A channel can be there for everyone to read, while only some roles write
  in it.
- **Removing someone** gives the server a new key. Everyone else gets it, sealed for
  each of them, and moves along by themselves, even if they were offline for up to
  180 days. Whoever was removed can't read what comes after, and their Sept deletes its
  copy of the server. What they wrote stays. Invites from before stop working. The owner
  finds this by clicking on someone's name. It goes for all of their devices, and can't be
  undone: whoever was removed stays out, also with a new invite.
  **Reset invites** gives a server a new key without removing anyone, for when an invite
  got into the wrong hands.
- **Messages** are signed by their author, encrypted with the server's key and
  stored in a local SQLite database by every member.
- **Files** can be up to 100 MB. Each is encrypted with a key of its own, which
  travels in the message. Pictures and videos show up in the chat, and whatever
  you open stays on your device. Phones note in photos and videos where they were
  taken. Sept removes that before it sends them.
- **Profiles** have a picture, a background and a few words about you. They are
  sent like messages, so everyone in your servers sees them and the node doesn't.
  GIFs can be up to 10 MB and travel like files.
- **Private messages** go to anyone you share a server with: the People tab
  lists them all, and clicking someone opens your chat with them. A chat works
  like a server with two members. Your app sends them its key, sealed so that only
  they can open it, so no invite is needed. Its messages go through the node of a
  server you share. The first message arrives as a request, which they can accept,
  answer or decline. A request on a node they don't use waits until they accept it, so
  nobody can make their app connect where they like.
- **Notes to yourself** are at the top of the People tab, marked "you". What you
  write there, files included, stays on your device. If you have several, it goes to
  those, and a node passes it on sealed.
- **Several devices** can be the same person. Click **Add a device** under Settings →
  Profile, and enter the code on the new one, under **I already use Sept**. It then has
  your servers, private messages and notes. What is unread or muted is still up to each
  device, and so are your own nodes. In the same place you remove a device that you lost or
  gave away. It can't read what comes after, and invites to your servers from before stop
  working. What it wrote stays. A new device can remove others after a day. Someone who set
  up Sept twice is two people. To become one, delete everything on one of the two, and add
  it.
- **12 words** show your friends that it's still you if you lose all your devices. The setup
  shows them once, and you can't get any later. Enter them on a new device, under
  **I already use Sept**, and ask for new invites. The servers that you own are yours again,
  and a private chat comes back by itself once you're both online in a server you share.
  Then remove the devices you lost.
- **A node** connects the members of a server. New servers go on Sept's own node in
  Sweden, which is open to everyone. It is one small program that anyone can host:
  add yours once, under Settings → Connection, and new servers go there instead.
  Invites carry the rest, so nobody else has to know about it. You can move a server
  to another node later. Members follow by themselves, or with a new invite
  if the old node is gone.
- **What a node does** is keep encrypted messages and files for up to 30 days for
  people who are offline, and forward calls. It can't read any of them, but it
  does see IP addresses, public keys and when people are online. It can also work out
  which devices are the same person's. If it loses its data, members restore the
  history from each other, though not the files.
- **Calls** go through the node, so you upload each screen once no matter how
  many people watch. You only receive the screens you choose to watch. Cameras
  show by themselves, but you only receive those you can see at the moment, and
  you can hide someone's in their menu. Click a screen or a camera to make it
  large, and the background to give everything the same size. You can also move
  someone's screen to a window of its own while you're in the call. Your own camera is
  off until you turn it on in a call. Sound and video are encrypted a second
  time inside the app, so the node can't see or hear them.
- **Closing the window** ends the call you're in, but Sept keeps running, with an icon
  in the menu bar or the tray, so you still get messages. You quit it from that icon.
  Your system tells you about new messages while you look elsewhere, and Sept's icon
  shows how many are unread. Settings → Notifications has all of this, and can start
  Sept when you log in. On a Linux desktop without a tray, closing the window quits.

### What to know before relying on it

- Whoever opens an invite in time can read the server, including its history, until the
  owner resets the invites. Those from Sept 0.8 and older have the server's key itself in
  them, so reset them once everyone in the server has a newer version.
- Someone who was removed keeps what they saved, and with a changed Sept their whole
  copy. With one they can also keep a member who was offline from hearing of the new
  key, and read what that member writes meanwhile. The owner's Sept tells them again
  once a day, while it runs.
- Through such a member they can even get a message or a made-up member into the server.
  A new key goes to everyone on the server's page, so look there before you reset invites or
  remove someone else, and remove whoever you don't know.
- If you remove the person who runs the server's node, move the server to another node
  first.
- Someone who was removed still knows the access token of the node, if it has one, and can
  use the node for other servers. A new token locks out everyone else too, until they get a
  new invite.
- Anyone in a server can delete what its node keeps for people who are offline, if they
  change their Sept for that. Messages come back from the other members, but files only
  from whoever sent them.
- What you delete or change is out of sight at once, and gone from everyone's device
  a month later. That doesn't go for what was written with Sept 0.8 or older, nor for
  someone who changes their Sept to keep it.
- Everyone in a server sees its roles, and who has them. What someone deletes with a role
  can't be brought back.
- The messages and files on your device are not encrypted. Use disk encryption.
- A file nobody else opened within 30 days is only on the device it came from.
- If you lose all your devices, what only they had is gone: your notes, and messages and
  files that nobody else has. The 12 words only bring back who you are. If you skipped them,
  or already used Sept before 0.9, not even that comes back. A second device keeps everything.
- Whoever has your words can become you, and you can't get others. So keep them secret. Each
  time you use them, they add a device to those you have. That works nine times.
- Whoever has one of your devices, unlocked, is you until you remove it on another one.
  They can also add devices, and remove yours. If you had no other one and came back with
  your 12 words, they can still say something in your name for up to a week, with a date
  from before.
- When you remove a device or a person, what they wrote stays as far as your app has it by
  then. The same goes for what is in a channel when you change who can write there.
- The date of a message is the one that its author's device gave it. With a changed Sept,
  someone can put a message of theirs between older ones, or date it up to a day ahead.
- A malicious node could cut off messages or calls, and replay sound or video
  from earlier in the same voice channel to someone who just joined. It can't
  make up messages. But if whoever runs it is also a member of the server, they
  could pass their own sound or video off as someone else's in a call.
- Sept's own node is a single server, run by the maintainer of Sept, and sees what
  any node sees. When it's full, the oldest messages and files on it make room for
  new ones. If that matters to you, run your own.
- If a node is down, so are the servers on it, until it returns or their owner
  moves them.
- Every few hours the app asks GitHub for a new version, so GitHub sees your IP
  address. Nothing is installed until you click the button.
- The design has not been audited.

## Run a node

With Docker, on a machine that people can reach at 203.0.113.7:

```bash
docker run -d --name sept-node --restart unless-stopped \
  -p 7378:7378 -p 7378:7378/udp -v sept-node:/data \
  ghcr.io/piheta/sept-node -host 203.0.113.7
docker exec sept-node sept-node -address
```

The second command prints the address of your node. Enter it in the app under
Settings → Connection. You don't need a domain or a certificate: the node makes
its own, and the address contains what the app recognizes it by. It also contains
an access token, so whoever has the address can use your node. People you invite
to a server get it along with the invite.

At home, use the address your router has on the internet, and forward port 7378 to
the machine, both TCP and UDP. Its number has to be the same outside and inside.

| Port | Protocol | For |
|------|----------|-----|
| 7378 | TCP | messages, files and signaling, and calls on networks that block UDP |
| 7378 | UDP | calls, and telling apps their own address |

The volume holds the node's key and token. Without them it gets a new address. If
the place changes, start the node with the new `-host`: the rest of the address
stays the same. [compose.yml](compose.yml) does the same with Docker Compose.

Without Docker, get the `sept-node` file for your system from the
[releases](https://github.com/piheta/sept/releases/latest), or build it with
`go build -o sept-node ./cmd/node`. Then:

```bash
./sept-node -data ./node-data -own-cert -host 203.0.113.7
```

`./sept-node -help` lists all options. Each can also be set as a variable, such as
`SEPT_NODE_HOST` for `-host`.

- **With a name** instead of an IP address, as in `-host sept.example.com`, add
  `-public-ip 203.0.113.7`, or calls won't get through NAT.
- **For everyone**, add `-open`. The address then has no access token in it.
- **With your own certificate**, use `-tls-cert` and `-tls-key` instead of
  `-own-cert`.
- **Behind a reverse proxy** that has a certificate and passes WebSockets on, leave
  `-own-cert` out. Port 7378 still has to be reachable directly over UDP, for calls.
  For networks that block UDP, add `-media-tcp-port 7379` and open that port too.
  Run the proxy on the same machine or local network. If it reaches the node from
  an address on the internet, the node takes everyone for one person, and the
  limits below hold for all of them together.

In Docker, the last two need `-own-cert=false`. The address to enter is then
`sept.example.com`, or `token@sept.example.com` if you use `-token` to decide who
may use the node, with `:443` at the end if that is the port of the proxy.

The node turns down logins meant for another name than `-host`, which stops other
nodes from passing on logins they received.

Forwarding a screen takes about 5 Mbit/s of upload per viewer. A camera takes up
to 1 Mbit/s, 0.35 in calls of more than four people, and 0.15 while everyone only
shows it small, below a shared screen. With ten cameras on, that is up to 32
Mbit/s, and up to 6 more for each one that someone makes large. A voice takes 0.17
Mbit/s for each listener, which is up to 15 Mbit/s with ten people.

Messages take up at most 4 GB of disk space and files 8 GB, of which a single
server can use 64 MB and 1 GB. The oldest make room for new ones. Each app can
send about 4 MB/s of messages.

One person can add a quarter of that space at once, and as much again over 30
days. The node tells people apart by their address on the internet, or by their
key if they come from the local network or through a reverse proxy. Someone with
many addresses, or with many keys behind a proxy, can still push out what others
stored, or hold up their files. Use `-token` if you only want people you know.

The node keeps up to 4096 connections open, and 256 from one address on the
internet. Addresses on the local network, such as a reverse proxy's, only count
towards the first. With `-own-cert`, it prints its address only the first time,
when it makes its key. After that, `sept-node -address` prints it.

## Build the app

You need Go 1.27+, [Bun](https://bun.sh) and the
[Wails](https://v3.wails.io) command line tool:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 dev        # run with live reload
wails3 package    # build the app into bin/
wails3 task test  # check and test everything
```

Set `SEPT_DATA` to a different folder to run as several people on one machine.
To work on the interface alone, run `bun run dev` in `frontend` and open
<http://127.0.0.1:9245/?mock>.

To release a version, push a tag whose message says what's new. GitHub then builds
a draft. The last command signs and publishes it, on the Mac that has the keys, and
apps update to it by themselves. With a suffix, such as `v1.2.3-rc.1`, they don't.

```bash
git tag -a v1.2.3
git push origin v1.2.3
wails3 task publish TAG=v1.2.3
```

Anyone can check that a file was built here, with
`gh attestation verify <file> --repo piheta/sept`. For the Mac that is
`sept-macos-unsigned.zip`, because the app is signed after GitHub built it.

| Folder | Contents |
|--------|----------|
| `cmd/node`, `internal/node` | the node |
| `internal/sfu` | call forwarding |
| `internal/app` | the app's logic, without any user interface |
| `internal/update`, `cmd/release` | updating the app, and signing what it updates to |
| `internal/store` | the history: signed entries, and what follows from them |
| `internal/invite`, `internal/identity` | keys and encryption |
| `frontend/src/lib/call.svelte.ts` | capturing, sending and receiving calls |
| `docs` | the website at [sept.chat](https://sept.chat) |

## Earlier versions

- [`legacy-2`](https://github.com/piheta/sept/tree/legacy-2): peer-to-peer, with a login server
- [`legacy`](https://github.com/piheta/sept/tree/legacy): the C++ proof of concept

## License

**Sept** is released under the [GPL v3 License](LICENSE).
