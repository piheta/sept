CREATE TABLE IF NOT EXISTS profile (
    id   INTEGER PRIMARY KEY CHECK (id = 1),
    name TEXT NOT NULL
);

-- What we show of ourselves. A row per part, see profile.go. "value" is the text,
-- or the id of the picture in "data", or empty if it was removed. "file" is the
-- File of its moving version, in JSON.
CREATE TABLE IF NOT EXISTS own_profile (
    part  TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    data  BLOB,
    file  BLOB
);

CREATE TABLE IF NOT EXISTS servers (
    id        TEXT PRIMARY KEY, -- room id derived from the secret
    name      TEXT NOT NULL,            -- from the invite, for as long as parts has none
    node      TEXT NOT NULL,            -- where it is now
    node_ord  TEXT NOT NULL DEFAULT '', -- of the entry that moved it there, if it ever moved
    home      TEXT NOT NULL DEFAULT '', -- where it was before the first of those
    owner     TEXT NOT NULL,
    secret    BLOB NOT NULL,            -- the first, which the id comes from
    key       BLOB,                     -- the one it uses now, once the owner replaced that. NULL if we got no copy
    key_n     INTEGER NOT NULL DEFAULT 0, -- how often they did, and the rest of invite.Key
    key_at    INTEGER NOT NULL DEFAULT 0,
    key_by    TEXT NOT NULL DEFAULT '',
    key_sig   BLOB,
    key_ord   TEXT NOT NULL DEFAULT '', -- of the entry that has it, or empty if we only know it from an invite
    storage   TEXT NOT NULL DEFAULT '',   -- the node's database that cursor belongs to
    cursor    INTEGER NOT NULL DEFAULT 0, -- last stored payload fetched from the node
    joined_at INTEGER NOT NULL,
    unsure    INTEGER NOT NULL DEFAULT 1, -- since when others may have more of it than we do, or 0 if they don't
    new       INTEGER NOT NULL DEFAULT 0, -- that was never 0 yet
    had       INTEGER NOT NULL DEFAULT 0, -- when we last knew that we have everything of it
    -- For a private chat, the other person. Its owner is empty, so nobody can change
    -- it, and its only channel is ChatChannel.
    peer      TEXT NOT NULL DEFAULT '',
    request   INTEGER NOT NULL DEFAULT 0, -- they wrote first, and we haven't answered
    knock     TEXT NOT NULL DEFAULT '',   -- the server to tell them about it in, until they know
    knocked   INTEGER NOT NULL DEFAULT 0, -- the knock is on its node
    offer     TEXT NOT NULL DEFAULT ''    -- the node they use for it, until we agree to that
);
CREATE UNIQUE INDEX IF NOT EXISTS chats_by_peer ON servers (peer) WHERE peer <> '';

CREATE TABLE IF NOT EXISTS members (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    key    TEXT NOT NULL,
    name   TEXT NOT NULL,
    until  INTEGER, -- once the owner removed them: the date of the newest entry of theirs that counts
    links  TEXT NOT NULL DEFAULT '', -- the list of their devices, as []identity.Link in JSON
    PRIMARY KEY (server, key)
) WITHOUT ROWID;

-- What follows from those lists: whose the devices in a server are, see devices.go. They are in
-- the order in which we heard of them.
CREATE TABLE IF NOT EXISTS devices (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    key    TEXT NOT NULL,
    person TEXT NOT NULL,
    until  INTEGER, -- like that of a member, once they removed it
    PRIMARY KEY (server, key)
);

CREATE INDEX IF NOT EXISTS devices_by_person ON devices (server, person);

-- What those lists come from: everything that anyone said about someone's devices, in the order in which
-- we heard it. Each is an identity.Link in JSON, and is only here if whoever it says ("by") signed it.
CREATE TABLE IF NOT EXISTS links (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id     TEXT NOT NULL,
    person TEXT NOT NULL,
    by     TEXT NOT NULL,
    adds   TEXT NOT NULL, -- a device, or empty
    link   TEXT NOT NULL,
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS links_by_maker ON links (server, person, by, (adds = ''));

-- The source of truth: everything members ever wrote, signed. The tables below
-- are derived from it and only exist to make reading fast. Where entries replace
-- each other, "ord" decides which one counts (see Entry.order). "author" is the device
-- that wrote an entry, and "person" whose it was, or empty if the entry doesn't count, see
-- devices.go. The other tables only have the person. "unsent" says what the node still has
-- to get, see node.go. "content" is what the entry says, until "gone" is a while ago, see
-- content.go.
CREATE TABLE IF NOT EXISTS entries (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id     TEXT NOT NULL,
    author TEXT NOT NULL,
    person TEXT NOT NULL DEFAULT '',
    at     INTEGER NOT NULL,
    body   BLOB NOT NULL,
    sig    BLOB NOT NULL,
    unsent INTEGER NOT NULL DEFAULT 0,
    gone   INTEGER NOT NULL DEFAULT 0, -- when we saw that something else counts instead
    content BLOB,
    came   INTEGER NOT NULL DEFAULT 0, -- when we got it, if that doesn't fit "at", see cameAt
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS entries_by_person ON entries (server, person, at);
CREATE INDEX IF NOT EXISTS entries_by_device ON entries (server, author);
CREATE INDEX IF NOT EXISTS entries_waiting ON entries (server, unsent, at) WHERE unsent;
CREATE INDEX IF NOT EXISTS entries_keeping ON entries (server) WHERE instr(body, CAST('"kind":"keep"' AS BLOB));
CREATE INDEX IF NOT EXISTS entries_rekeying ON entries (server) WHERE instr(body, CAST('"kind":"key"' AS BLOB));
DROP INDEX IF EXISTS entries_by_time;
DROP INDEX IF EXISTS entries_unsent;

CREATE TABLE IF NOT EXISTS messages (
    arrival INTEGER PRIMARY KEY AUTOINCREMENT, -- local order, used for unread counts
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id      TEXT NOT NULL,
    channel TEXT NOT NULL,
    author  TEXT NOT NULL,
    sent_at INTEGER NOT NULL,
    text    TEXT NOT NULL,
    reply   TEXT NOT NULL DEFAULT '',
    place   INTEGER NOT NULL DEFAULT 0, -- where it's shown: sent_at, or when it came, see cameAt
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS messages_by_place ON messages (server, channel, place, sent_at, id);
DROP INDEX IF EXISTS messages_by_time;

-- Edits. Kept apart from messages because they can arrive before the message they change.
CREATE TABLE IF NOT EXISTS revisions (
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    message TEXT NOT NULL,
    author  TEXT NOT NULL,
    ord     TEXT NOT NULL,
    text    TEXT NOT NULL,
    PRIMARY KEY (server, message, author)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS reactions (
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    message TEXT NOT NULL,
    author  TEXT NOT NULL,
    emote   TEXT NOT NULL,
    ord     TEXT NOT NULL,
    active  INTEGER NOT NULL,
    PRIMARY KEY (server, message, author, emote)
) WITHOUT ROWID;

-- What members show of themselves, like own_profile. What a device shows of itself
-- (PartDevice) is under its own key.
CREATE TABLE IF NOT EXISTS profiles (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    key    TEXT NOT NULL,
    part   TEXT NOT NULL,
    ord    TEXT NOT NULL,
    value  TEXT NOT NULL,
    data   BLOB,
    file   BLOB,
    PRIMARY KEY (server, key, part)
);
CREATE INDEX IF NOT EXISTS profiles_by_person ON profiles (key, part, ord, value);

-- What was said about a server itself: its name, its channels, its roles and more, see parts.go.
-- All of it stays, as someone can lose the right to say it, and get it back. "needs" is that right, or
-- empty if nobody can take it from them. "counts" is 1 or 0, and goes by the rights that people have now,
-- see weigh in roles.go. It comes early in the key, so that what doesn't count is never in the way.
CREATE TABLE IF NOT EXISTS parts (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    counts INTEGER NOT NULL,
    part   TEXT NOT NULL,
    at     INTEGER NOT NULL,
    id     TEXT NOT NULL, -- of the entry. The channel of a private chat has none
    person TEXT NOT NULL,
    needs  TEXT NOT NULL,
    value  TEXT NOT NULL, -- empty if there is none any more
    PRIMARY KEY (server, counts, part, at, id)
) WITHOUT ROWID;

-- What people listed so that it stays, see keep.go. "id" is that of an entry, or what the list is about,
-- which says that it's complete. "by" is the entry that has the list.
CREATE TABLE IF NOT EXISTS keeps (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id     TEXT NOT NULL,
    by     TEXT NOT NULL,
    PRIMARY KEY (server, id, by)
) WITHOUT ROWID;

-- The same for those lists that count: who made them and when, and until when that device was there, if it's
-- out. CROSS is for SQLite here, or it would look through all that someone wrote first.
DROP VIEW IF EXISTS kept;
CREATE VIEW kept AS SELECT k.*, e.at, e.person AS who, (SELECT until FROM devices d WHERE d.server = k.server AND d.key = e.author) AS until
    FROM keeps k CROSS JOIN entries e ON e.server = k.server AND e.id = k.by AND e.person <> '';

-- Those that are complete, about a device or a person who is out, and by someone who may say what stays of
-- them. One from before that is nothing to go by, or whoever has a device for a moment could leave an empty
-- one about another. Nor is one by a device that is out itself, unless it was there for longer. So no two can
-- decide about each other.
DROP VIEW IF EXISTS closed;
CREATE VIEW closed AS SELECT k.* FROM devices o CROSS JOIN kept k ON k.server = o.server AND k.id = 'device/' || o.key
        AND k.at >= o.until AND k.who = o.person AND (k.until IS NULL OR k.until > o.until)
    UNION ALL SELECT k.* FROM members o CROSS JOIN kept k ON k.server = o.server AND k.id = 'person/' || o.key
        AND k.at >= o.until AND k.who = (SELECT owner FROM servers WHERE id = k.server);

-- What goes on to count without the right that it took, as it's on a list which counts. "part" is that of the
-- list. SQLite has to begin with those, so that lists which don't count are never in the way.
DROP VIEW IF EXISTS stays;
CREATE VIEW stays AS SELECT l.server, l.part, l.needs, k.id FROM parts l CROSS JOIN keeps k ON k.server = l.server AND k.by = l.id
    WHERE l.counts = 1 AND l.part GLOB 'keep/*';

-- What holds now: the newest of each part that counts.
DROP VIEW IF EXISTS now;
CREATE VIEW now AS SELECT * FROM parts p WHERE counts = 1
    AND NOT EXISTS (SELECT 1 FROM parts n WHERE n.server = p.server AND n.counts = 1 AND n.part = p.part AND (n.at, n.id) > (p.at, p.id));

-- The channels that there are. Later versions may have other kinds, which we can't show.
DROP VIEW IF EXISTS listed;
CREATE VIEW listed AS SELECT server, part, substr(part, 9) AS id, value FROM now
    WHERE part GLOB 'channel/*' AND nullif(value, '') ->> 'kind' IN ('text', 'voice');

-- The messages that count. Nobody who may do that has deleted them. And whoever wrote them can do that
-- now: either everyone can in that channel, or they own the server or have one of the roles in "write".
-- Or someone listed the message before that changed, see keep.go.
DROP VIEW IF EXISTS shown;
CREATE VIEW shown AS SELECT * FROM messages m
    WHERE NOT EXISTS (SELECT 1 FROM parts d WHERE d.server = m.server AND d.counts = 1 AND d.part = 'delete/' || m.id)
    AND NOT EXISTS (
        SELECT 1 FROM (SELECT nullif(value, '') ->> 'write' AS write FROM now c WHERE c.server = m.server AND c.part = 'channel/' || m.channel)
        WHERE write IS NOT NULL AND m.author <> (SELECT owner FROM servers WHERE id = m.server)
        AND NOT EXISTS (
            SELECT 1 FROM json_each((SELECT value -> ('$.has."' || m.author || '"') FROM now r WHERE r.server = m.server AND r.part = 'roles')) h
            WHERE h.value IN (SELECT w.value FROM json_each(write) w))
        AND NOT EXISTS (
            SELECT 1 FROM stays s WHERE s.server = m.server AND s.id = m.id AND s.part IN ('keep/roles', 'keep/channel/' || m.channel)));

CREATE TABLE IF NOT EXISTS reads (
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    channel TEXT NOT NULL,
    arrival INTEGER NOT NULL,
    PRIMARY KEY (server, channel)
) WITHOUT ROWID;

-- Rooms that our own servers moved out of, to another node or because of a new key.
-- Members who were offline look for the server there first, so we leave word of where it
-- went. "told" is when we last did.
CREATE TABLE IF NOT EXISTS left_rooms (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    node   TEXT NOT NULL,
    key    BLOB NOT NULL, -- the secret that it used there
    at     INTEGER NOT NULL,
    told   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server, node, key)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

-- Up to 0.9, parts was these two. Up to 0.8, people could connect to each other without the
-- node, and up to 0.7, left_nodes was what left_rooms is now.
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS server_parts;
DROP TABLE IF EXISTS addresses;
DROP TABLE IF EXISTS left_nodes;
DELETE FROM settings WHERE name = 'direct';

-- People whose private chats we turned down. Knocks from them are ignored, until we
-- write to them ourselves.
CREATE TABLE IF NOT EXISTS declined (
    key TEXT PRIMARY KEY
) WITHOUT ROWID;
