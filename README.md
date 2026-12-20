# Sept /ʂɛpt/
[![Tests](https://img.shields.io/github/actions/workflow/status/piheta/sept/go.yml?logo=github&label=tests)](https://github.com/piheta/sept/actions/workflows/go.yml)
[![License: GPL v3](https://img.shields.io/badge/License-GPL%20v3-blue.svg)](https://www.gnu.org/licenses/gpl-3.0)

Chat and calls for small groups, similar to Discord, but without a central
service. Your history lives on your own devices, and several people can share
their screens in the same call.

## How it works

- **Servers** have text and voice channels. You join one with an invite link,
  which contains the server's secret key. There are no accounts to register:
  you are a key pair that is created on your device.
- **Messages** are signed by their author, encrypted with the server's key and
  stored in a local SQLite database by every member.
- **Files** can be up to 100 MB. Each is encrypted with a key of its own, which
  travels in the message. Pictures and videos show up in the chat, and whatever
  you open stays on your device.
- **Profiles** have a picture, a background and a few words about you. They are
  sent like messages, so everyone in your servers sees them and the node doesn't.
  GIFs can be up to 10 MB and travel like files.
- **A node** connects the members of a server. It is one small program that anyone
  can host. You add yours once, under Settings → Connection, and from then on
  create servers by name. Invites carry the rest, so nobody else has to know about
  it. You can move a server to another of your nodes later. Members follow by
  themselves, or with a new invite if the old node is gone.
- **What a node does** is keep encrypted messages and files for up to 30 days for
  people who are offline, and forward calls. It can't read any of them, but it
  does see IP addresses, public keys and when people are online. If it loses its
  data, members restore the history from each other, though not the files.
- **Calls** go through the node, so you upload each screen once no matter how
  many people watch. You only receive the screens you choose to watch. Sound and
  video are encrypted a second time inside the app, so the node only forwards
  them.
- **Direct connections** are off until you turn them on under Settings →
  Connection. Two members who both did that reach each other without the node:
  with messages, files, and calls of up to four people who all allow it. The
  node introduces them, or a member who is connected to both. From then on they
  can do without it, and carry on if it goes down. If their routers don't allow
  a direct connection, everything goes through the node as usual. The node still
  keeps a sealed copy of messages and files for people who are offline.

### What to know before relying on it

- Whoever has an invite can read the server, including its history. There is no
  way yet to remove someone or to replace a leaked key.
- Deleted and edited messages disappear from view, but the signed originals stay
  in everyone's database. So do earlier pictures and texts of profiles.
- With direct connections on, the members of your servers can see your IP
  address. Otherwise only the node does. And you upload a screen once for each
  person who watches.
- The messages and files on your device are not encrypted. Use disk encryption.
- A file nobody else opened within 30 days is only on the device it came from.
- If you lose your device, you lose your identity. There is no recovery yet.
- A malicious node could cut off messages or calls, and replay sound or video
  from earlier in the same voice channel to someone who just joined. It can't
  make up anything new.
- If a node is down, so are the servers on it, until it returns or their owner
  moves them. Only people who are connected directly can carry on.
- The design has not been audited.

## Run a node

```bash
go build -o sept-node ./cmd/node
./sept-node -data ./node-data -host sept.example.com -public-ip 203.0.113.7
```

`-host` is the name you enter in the app. The node turns down logins meant for
another name, which stops other nodes from passing on logins they received. The
names in its TLS certificate count as well. `-public-ip` is only needed behind
NAT.

| Port | Protocol | For |
|------|----------|-----|
| 7378 | TCP | messages, files and signaling |
| 7378 | UDP | calls, and telling apps their own address |
| 7379 | TCP | calls on networks that block UDP |

Over the internet the app insists on TLS, so give the node a certificate with
`-tls-cert` and `-tls-key`, or put it behind a reverse proxy that passes
WebSockets on. Use `-token` to
decide who may use the node; its address is then `token@host`, and whoever you
invite to a server gets it along with the invite.
Forwarding a screen takes about 5 Mbit/s of upload per viewer. Messages take up
at most 4 GB of disk space and files 8 GB, of which a single server can use 64 MB
and 1 GB. The oldest make room for new ones.

Nobody needs to open ports for direct connections. If yours never work, your
router may be strict about them: forwarding UDP port 7377 to your computer helps.

## Build the app

You need Go 1.26+, [Bun](https://bun.sh) and the
[Wails](https://v3.wails.io) command line tool:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 dev        # run with live reload
wails3 package    # build the app into bin/
wails3 task test  # check and test everything
```

Set `SEPT_DATA` to a different folder to run as several people on one machine.
To work on the interface alone, run `bun run dev` in `frontend` and open
<http://127.0.0.1:9245/?mock>.

| Folder | Contents |
|--------|----------|
| `cmd/node`, `internal/node` | the node |
| `internal/sfu` | call forwarding |
| `internal/direct` | connections between members without the node |
| `internal/app` | the app's logic, without any user interface |
| `internal/store` | the history: signed entries, and what follows from them |
| `internal/invite`, `internal/identity` | keys and encryption |
| `frontend/src/lib/call.svelte.ts` | capturing, sending and receiving calls |
| `frontend/src/lib/direct.ts` | calls without the node |

## Earlier versions

- [before the remake](https://github.com/piheta/sept/tree/c545503): peer-to-peer, with a login server
- [`legacy`](https://github.com/piheta/sept/tree/legacy): the C++ proof of concept

## License

**Sept** is released under the [GPL v3 License](LICENSE).
