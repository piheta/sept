# Running a node

A node connects the members of a server: it passes sealed messages and files on, keeps
them for whoever is offline, and forwards calls. It can't read any of them. [How Sept
works](how-it-works.md#nodes) says what it does see.

## With Docker

On a machine that people can reach at 203.0.113.7:

```bash
docker run -d --name sept-node --restart unless-stopped \
  -p 7378:7378 -p 7378:7378/udp -v sept-node:/data \
  ghcr.io/piheta/sept-node -host 203.0.113.7
docker exec sept-node sept-node -address
```

The second command prints the address of your node. Enter it in the app under Settings →
Connection. You don't need a domain or a certificate: the node makes its own, and the
address contains what the app recognizes it by. It also contains an access token, so
whoever has the address can use your node. People you invite to a server get it along with
the invite.

The volume holds the node's key and token. Without them it gets a new address. If the
place changes, start the node with the new `-host`: the rest of the address stays the
same. [compose.yml](../compose.yml) does the same with Docker Compose.

## At home, and which ports

Use the address your router has on the internet, and forward port 7378 to the machine,
both TCP and UDP. Its number has to be the same outside and inside.

| Port | Protocol | For |
|------|----------|-----|
| 7378 | TCP | messages, files and signaling, and calls on networks that block UDP |
| 7378 | UDP | calls, and telling apps their own address |

## Without Docker

Get the `sept-node` file for your system from the
[releases](https://github.com/piheta/sept/releases/latest), or build it with `go build -o
sept-node ./cmd/node`. Then:

```bash
./sept-node -data ./node-data -own-cert -host 203.0.113.7
```

`./sept-node -help` lists all options. Each can also be set as a variable, such as
`SEPT_NODE_HOST` for `-host`.

With `-own-cert`, the node prints its address only the first time, when it makes its key.
After that, `./sept-node -data ./node-data -address` prints it.

## Names, certificates and who may use it

- **With a name** instead of an IP address, as in `-host sept.example.com`, add
  `-public-ip 203.0.113.7`, or calls won't get through NAT.
- **For everyone**, add `-open`. The address then has no access token in it.
- **With your own certificate**, use `-tls-cert` and `-tls-key` instead of `-own-cert`.
- **Behind a reverse proxy** that has a certificate and passes WebSockets on, leave
  `-own-cert` out. Port 7378 still has to be reachable directly over UDP, for calls. For
  networks that block UDP, add `-media-tcp-port 7379` and open that port too. Run the
  proxy on the same machine or local network. If it reaches the node from an address on
  the internet, the node takes everyone for one person, and the limits below hold for all
  of them together.

In Docker, the last two need `-own-cert=false`. The address to enter is then
`sept.example.com`, or `token@sept.example.com` if you use `-token` to decide who may use
the node, with `:443` at the end if that is the port of the proxy.

The node turns down logins meant for another name than `-host`, which stops other nodes
from passing on logins they received.

## How much it takes

**Bandwidth.** Forwarding a screen takes about 5 Mbit/s of upload per viewer. A camera
takes up to 1 Mbit/s, 0.35 in calls of more than four people, and 0.15 while everyone only
shows it small, below a shared screen. With ten cameras on, that is up to 32 Mbit/s, and
up to 6 more for each one that someone makes large. A voice takes 0.17 Mbit/s for each
listener, which is up to 15 Mbit/s with ten people.

**Disk.** Messages take up at most 4 GB of disk space and files 8 GB, of which a single
server can use 64 MB and 1 GB. The oldest make room for new ones. Each app can send about
4 MB/s of messages.

One person can add a quarter of that space at once, and as much again over 30 days. The
node tells people apart by their address on the internet, or by their key if they come
from the local network or through a reverse proxy. Someone with many addresses, or with
many keys behind a proxy, can still push out what others stored, or hold up their files.
Use `-token` if you only want people you know.

**Connections.** The node keeps up to 4096 connections open, and 256 from one address on
the internet. Addresses on the local network, such as a reverse proxy's, only count
towards the first.
