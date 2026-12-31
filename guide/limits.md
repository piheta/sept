# What to know before relying on Sept

**The design has not been audited.** Below is what we know of.

## Invites and people who were removed

- Whoever opens an invite in time can read the server, including its history, until it gets
  a new key. That's when the owner removes someone, or when someone removes a device.
  Invites from Sept 0.8 and older have the key itself in them, so with a changed Sept they
  work until then, too.
- Someone who was removed keeps what they saved, and with a changed Sept their whole copy.
  With one they can also keep a member who was offline from hearing of the new key, and
  read what that member writes meanwhile. The owner's Sept tells them again once a day,
  while it runs.
- Through such a member they can even get a message or a made-up member into the server. A
  new key goes to everyone on the server's page, so look there before you remove
  someone else, and remove whoever you don't know.
- If you remove the person who runs the server's node, move the server to another node
  first.
- Someone who was removed still knows the access token of the node, if it has one, and can
  use the node for other servers. A new token locks out everyone else too, until they get
  a new invite.

## What is kept, and what is gone

- The messages and files on your device are not encrypted. Use disk encryption.
- What you delete or change is out of sight at once, and gone from everyone's device a
  month later. That doesn't go for what was written with Sept 0.8 or older, nor for
  someone who changes their Sept to keep it.
- After 30 days, or earlier if the node is full, a file is only on the devices of whoever
  sent or opened it. You get it from them if one of them is online when you click on it.
- Anyone in a server can delete what its node keeps for people who are offline, if they
  change their Sept for that. Messages then come back from the other members, and files once
  someone clicks on them. With a changed Sept, others in the server can see who does.
- Everyone in a server sees its roles, and who has them. What someone deletes with a role
  can't be brought back.
- The date of a message is the one that its author's device gave it. With a changed Sept,
  someone can choose another one. If your app already had everything from that time, the
  message stands where it came in, and says when it's from. Otherwise it goes by its date,
  so don't take that as proof.
- When you remove a device or a person, what they wrote stays as far as your app has it. The
  same goes for what is in a channel when you change who can write there. If others may have
  more, your app waits until it has that too, for up to a week.

## Your devices and the 12 words

- If you lose all your devices, what only they had is gone: your notes, and messages and
  files that nobody else has. The 12 words only bring back who you are. If you skipped
  them, or already used Sept before 0.9, not even that comes back. A second device keeps
  everything.
- Whoever has your words can become you, and you can't get others. So keep them secret.
  Each time you use them, they add a device to those you have. That works nine times.
- Whoever has one of your devices, unlocked, is you until you remove it on another one.
  They can also add devices, and remove yours. If you had no other one and came back with
  your 12 words, they can still say something in your name for up to a week, with a date
  from before.

## Nodes

- A malicious node could cut off messages or calls, and replay sound or video from earlier
  in the same voice channel to someone who just joined. It can't make up messages. But if
  whoever runs it is also a member of the server, they could pass their own sound or video
  off as someone else's in a call.
- Sept's own node is a single server, run by the maintainer of Sept, and sees what any
  node sees. When it's full, the oldest messages and files on it make room for new ones.
  If that matters to you, run your own.
- If a node is down, so are the servers on it, until it returns or their owner moves them.

## Updates and systems

- Every hour the app asks GitHub for a new version, so GitHub sees your IP address. New
  versions install by themselves, after the app has checked that we signed them. Only the
  `.deb` waits for you.
- Until version 1, a new version can mean that older ones no longer work together with it.
  The release notes say who has to update.
- On Linux, calls, cameras and shared screens don't work yet.
