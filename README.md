<div align="center">

<img src="build/appicon.svg" width="120" height="120" alt="">

# Sept /ʂɛpt/

**Chat, calls and shared screens for a group of friends.**<br>
No accounts. Your messages are kept on your own devices, and the node that passes them on can't read them.

[![Release](https://img.shields.io/github/v/release/piheta/sept?label=release&color=3b82f6)](https://github.com/piheta/sept/releases/latest)
[![Tests](https://img.shields.io/github/actions/workflow/status/piheta/sept/go.yml?branch=main&logo=github&label=tests)](https://github.com/piheta/sept/actions/workflows/go.yml)
[![CodeQL](https://img.shields.io/github/actions/workflow/status/piheta/sept/codeql.yml?branch=main&logo=github&label=CodeQL)](https://github.com/piheta/sept/actions/workflows/codeql.yml)
[![License: GPL v3](https://img.shields.io/badge/license-GPL%20v3-blue)](LICENSE)<br>
[![macOS, Windows, Linux](https://img.shields.io/badge/runs%20on-macOS%20%7C%20Windows%20%7C%20Linux-555)](#install)
[![Go](https://img.shields.io/github/go-mod/go-version/piheta/sept?logo=go&logoColor=white&label=Go)](go.mod)
[![Svelte 5](https://img.shields.io/badge/Svelte-5-ff3e00?logo=svelte&logoColor=white)](frontend)
[![Wails 3](https://img.shields.io/badge/Wails-3-df0000?logo=wails&logoColor=white)](https://v3.wails.io)
[![Node: Docker image](https://img.shields.io/badge/node-Docker%20image-2496ed?logo=docker&logoColor=white)](#run-a-node)

[**Download**](#install) · [Website](https://sept.chat) · [How it works](#how-it-works) · [Run a node](#run-a-node)

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="guide/pictures/call.webp">
  <img src="guide/pictures/sept.webp" width="960" alt="An evening in Sept: a message comes in, everyone meets in a call with cameras and shared screens, a chat is dragged next to it, and the weekend is planned on the server's page">
</picture>

</div>

## What you get

- **Servers** with text and voice channels, roles, plans and pinned messages.
- **Calls** with cameras and several shared screens at once. You pick which screens to
  watch, make one large, or move it to a window of its own.
- **Split view.** Drag a channel or a person out of the sidebar to open them next to
  what's there, such as a chat beside a call. Drag it out of Sept, and it gets a window
  of its own.
- **Private messages** to anyone you share a server with, and notes to yourself.
- **Files** up to 100 MB. Sept removes where a photo or video was taken before it sends
  it.
- **No accounts.** No email address and no phone number: pick a name, and you're in. All
  your devices can be you.
- **Encrypted on your device.** Messages, files, sound and video are sealed before they
  leave it.
- **A node of your own**, if you like. It's one small program. Until then, you use ours
  for free.

<p align="center">
  <img src="guide/pictures/chat.webp" width="412" alt="A private chat with a photo in it">
  <img src="guide/pictures/cameras.webp" width="412" alt="A call with cameras">
</p>

## Install

| Your system | Download | |
|---|---|---|
| **macOS** 13 or later | [sept-macos.dmg](https://github.com/piheta/sept/releases/latest/download/sept-macos.dmg) | Open it and drag Sept to Applications |
| **Windows** 10 or later | [sept-windows-amd64.exe](https://github.com/piheta/sept/releases/latest/download/sept-windows-amd64.exe) | There is no installer: put it where you want to keep it |
| **Linux**: Ubuntu 24.04, Debian 13 or later | [sept-linux-amd64.deb](https://github.com/piheta/sept/releases/latest/download/sept-linux-amd64.deb) | Chat only. **Calls don't work on Linux yet** |

[All files](guide/install.md) has those for Windows and Linux on ARM, and for other kinds
of Linux.

> [!NOTE]
> Windows says the first time that it protected your PC, because Microsoft doesn't know
> the makers of Sept. Click **More info**, then **Run anyway**.

Then:

1. Open Sept and pick a name. Write down the 12 words it shows you: they're the only way
   back if you lose all your devices.
2. Click **Create a server**.
3. Send your friends the invite link.

From then on, Sept [keeps itself up to date](guide/install.md#updates). Only the `.deb`
has to be updated by hand.

## How it works

You are a key that is made on your device, and so is everyone else. A server has a secret
key that only its members have. Your app seals every message with it and hands it to a
**node**, which passes it on, and keeps it for up to 30 days for whoever is offline. Every
member's device keeps the whole history. Calls go through the node too, encrypted once
more by the app.

| | Members of the server | Whoever runs the node |
|---|---|---|
| Messages, names, files | yes | no |
| Sound, cameras, screens | yes | no |
| IP addresses | no | yes |
| Who is online, and when | yes | yes, as public keys |

New servers go on Sept's own node in Sweden, which is open to everyone, unless you add one
of yours.

**[How it works, in full](guide/how-it-works.md)**: invites, roles, removing someone,
several devices, the 12 words, private messages and calls.

### What to know before relying on it

- **The design has not been audited.**
- Whoever opens an invite link in time can read the server, including its history, until
  the owner removes someone.
- The messages and files on your device are not encrypted there. Use disk encryption.
- If you lose all your devices, your notes are gone. The 12 words only bring back who you
  are.
- A node can't read anything, but it sees IP addresses and when people are online. A
  malicious one could cut off messages or calls.
- Sept is young. Until version 1, everyone has to keep up with new versions.

**[The full list](guide/limits.md)** has more, and is worth reading before you count on
Sept for something that matters.

## Run a node

With Docker, on a machine that people can reach at 203.0.113.7:

```bash
docker run -d --name sept-node --restart unless-stopped \
  -p 7378:7378 -p 7378:7378/udp -v sept-node:/data \
  ghcr.io/piheta/sept-node -host 203.0.113.7
docker exec sept-node sept-node -address
```

The second command prints your node's address. Enter it in Sept under Settings →
**Connection**, and your new servers go there. You don't need a domain or a certificate,
and people you invite get the address with the invite.

**[More about nodes](guide/node.md)**: at home, without Docker, behind a reverse proxy,
and how much room and bandwidth one needs.

## Build it

You need Go 1.27+, [Bun](https://bun.sh) and [Wails](https://v3.wails.io):

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 dev        # run with live reload
wails3 package    # build the app into bin/
```

[CONTRIBUTING.md](CONTRIBUTING.md) says where everything is, and how to test and release
it.

## Earlier versions

[`legacy-2`](https://github.com/piheta/sept/tree/legacy-2) was peer-to-peer, with a login
server. [`legacy`](https://github.com/piheta/sept/tree/legacy) is the C++ proof of
concept.

## License

**Sept** is released under the [GPL v3 License](LICENSE). The pictures show invented
people, and [some of what is in them](guide/pictures/README.md) has a license of its own.
