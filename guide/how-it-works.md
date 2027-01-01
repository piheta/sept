# How Sept works

There are no accounts to register: you are a key that is created on your device.
Everything in a server is signed by its author, encrypted with the server's key, and kept
by every member. What passes it on is a [node](#nodes), which can't read any of it. [What
to know before relying on it](limits.md) has the limits of all this.

## Servers and invites

Servers have text and voice channels. You join one with an invite link, which works for a
week. The link only has a code in it. The server's secret key waits on the node until
then, sealed in a way that takes the code to open it.

If you post an invite in a chat, everyone sees the server's name and picture there, and a
button to join. Sept gets those from the node that the invite is on, which then sees that
you looked. So it only does that by itself if the chat is on the same node. Otherwise the
invite just names its node, until you click on **Show**.

Click on the house beside a server's name to see its members, plans and pinned messages.
The owner can give it pictures and a description, and drag its channels into the order
everyone sees.

**Roles** let others do that, too: change the server's page, add and change channels, or
delete what someone else wrote. The owner makes them, and gives them to people on the
server's page. A channel can be there for everyone to read, while only some roles write in
it.

## Removing someone

This gives the server a new key. Everyone else gets it, sealed for each of them, and moves
along by themselves, even if they were offline for up to 180 days. Whoever was removed
can't read what comes after, and their Sept deletes its copy of the server. What they
wrote stays. Invites from before stop working.

The owner finds this by clicking on someone's name. It goes for all of their devices, and
can't be undone: whoever was removed stays out, also with a new invite.

## Messages, files and profiles

- **Messages** are signed by their author, encrypted with the server's key and stored in a
  local SQLite database by every member. If one comes in long after it was written, say
  because someone had no connection, it stands where it came in, and says when it's from.
- **Files** can be up to 100 MB. Each is encrypted with a key of its own, which travels in
  the message. Pictures and videos show up in the chat, and whatever you open stays on
  your device. Phones note in photos and videos where they were taken. Sept removes that
  before it sends them.
- **Profiles** have a picture, a background and a few words about you. They are sent like
  messages, so everyone in your servers sees them and the node doesn't. GIFs can be up to
  10 MB and travel like files.

## Private messages and notes

Private messages go to anyone you share a server with: the People tab lists them all, and
clicking someone opens your chat with them. A chat works like a server with two members.
Your app sends them its key, sealed so that only they can open it, so no invite is needed.
Its messages go through the node of a server you share.

The first message arrives as a request, which they can accept, answer or decline. A
request on a node they don't use waits until they accept it, so nobody can make their app
connect where they like.

Any chat can have a window of its own, next to the one with everything else: drag it out of
Sept, or right-click it. That also goes for the channels of a server.

**Notes to yourself** are at the top of the People tab, marked "you". What you write
there, files included, stays on your device. If you have several, it goes to those, and a
node passes it on sealed.

## Several devices

Several devices can be the same person. Click **Add a device** under Settings → Profile,
and enter the code on the new one, under **I already use Sept**. It then has your servers,
private messages and notes. What is unread or muted is still up to each device, and so are
your own nodes.

In the same place you remove a device that you lost or gave away. It can't read what comes
after, and invites to your servers from before stop working. What it wrote stays. A new
device can remove others after a day.

Someone who set up Sept twice is two people. To become one, delete everything on one of
the two, and add it.

## The 12 words

They show your friends that it's still you if you lose all your devices. The setup shows
them once, and you can't get any later. Enter them on a new device, under **I already use
Sept**, and ask for new invites. The servers that you own are yours again, and a private
chat comes back by itself once you're both online in a server you share. Then remove the
devices you lost.

## Nodes

A node connects the members of a server. New servers go on Sept's own node in Sweden,
which is open to everyone. It is one small program that anyone can host: [run
one](node.md), add it once under Settings → Connection, and new servers go there instead.
Invites carry the rest, so nobody else has to know about it. You can move a server to
another node later. Members follow by themselves, or with a new invite if the old node is
gone.

What a node does is keep encrypted messages and files for people who are offline, and
forward calls. It keeps them for up to 30 days, or less if it's full. It can't read any of
them, but it does see IP addresses, public keys and when people are online. It can also
work out which devices are the same person's, and it hears who looks at the picture of
whose screen before joining a call. If it loses its data, members restore the history from
each other, and files when someone clicks on them.

## Calls

Calls go through the node, so you upload each screen once no matter how many people watch.
You only receive the screens you choose to watch, or point at. Cameras show by themselves, but you only
receive those you can see at the moment, and you can hide someone's in their menu.

Voices go first. If your connection is too slow for all pictures, those wait, and cameras
get less sharp for you until it's better. If that isn't enough, Sept takes screens and cameras
away one by one.

Click a screen or a camera to make it large, and the background to give everything the
same size. You can also move someone's screen to a window of its own while you're in the
call. Your own camera is off until you turn it on in a call.

Before you join, you can see what someone shares: rest the pointer on the screen next to
their name in the sidebar. Everyone in the server gets the same small picture there, which
is up to five minutes old. Normal text is too small to read in it, but large headings
aren't. Whoever shares doesn't hear who looked.

Sound and video are encrypted a second time inside the app, so the node can't see
or hear them. The same goes for those pictures.

On Linux, calls don't work yet, because the system's web view comes without what they
need. Chats do.

## When the window is closed

Closing the window ends the call you're in, but Sept keeps running, with an icon in the
menu bar or the tray, so you still get messages. You quit it from that icon. Your system
tells you about new messages while you look elsewhere, and Sept's icon shows how many are
unread. Settings → Notifications has all of this, and can start Sept when you log in. On a
Linux desktop without a tray, closing the window quits.
