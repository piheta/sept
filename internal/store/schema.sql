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
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS entries_by_person ON entries (server, person, at);
CREATE INDEX IF NOT EXISTS entries_waiting ON entries (server, unsent, at) WHERE unsent;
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
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS messages_by_time ON messages (server, channel, sent_at, id);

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
-- All of it stays, as messages go by what held at their date, and as someone can lose the right to
-- say it. "needs" is that right, or empty if nobody can take it from them. "counts" is 1 or 0, and
-- goes by the rights that people have now, see weigh in roles.go. It comes early in the key, so that
-- what doesn't count is never in the way, however much there is.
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

-- What holds now: the newest of each part that counts.
DROP VIEW IF EXISTS now;
CREATE VIEW now AS SELECT * FROM parts p WHERE counts = 1
    AND NOT EXISTS (SELECT 1 FROM parts n WHERE n.server = p.server AND n.counts = 1 AND n.part = p.part AND (n.at, n.id) > (p.at, p.id));

-- The channels that there are. Later versions may have other kinds, which we can't show.
DROP VIEW IF EXISTS listed;
CREATE VIEW listed AS SELECT server, part, substr(part, 9) AS id, value FROM now
    WHERE part GLOB 'channel/*' AND nullif(value, '') ->> 'kind' IN ('text', 'voice');

-- Those in which not everyone can write, or once couldn't. Dates decide there what counts.
DROP VIEW IF EXISTS limited;
CREATE VIEW limited AS SELECT DISTINCT server, substr(part, 9) AS channel FROM parts
    WHERE counts = 1 AND part GLOB 'channel/*' AND nullif(value, '') ->> 'write' IS NOT NULL;

-- The messages that count. Nobody who may do that has deleted them. And whoever wrote them could do
-- that at their date: either everyone could in that channel, or they own the server or had one of the
-- roles in "write".
DROP VIEW IF EXISTS shown;
CREATE VIEW shown AS SELECT * FROM messages m
    WHERE NOT EXISTS (SELECT 1 FROM parts d WHERE d.server = m.server AND d.counts = 1 AND d.part = 'delete/' || m.id)
    AND NOT EXISTS (
        SELECT 1 FROM (SELECT nullif(value, '') ->> 'write' AS write FROM parts c WHERE c.server = m.server AND c.counts = 1
            AND c.part = 'channel/' || m.channel AND c.at <= m.sent_at ORDER BY c.at DESC, c.id DESC LIMIT 1)
        WHERE write IS NOT NULL AND m.author <> (SELECT owner FROM servers WHERE id = m.server)
        AND NOT EXISTS (
            SELECT 1 FROM json_each((SELECT value -> ('$.has."' || m.author || '"') FROM parts r WHERE r.server = m.server AND r.counts = 1
                AND r.part = 'roles' AND r.at <= m.sent_at ORDER BY r.at DESC, r.id DESC LIMIT 1)) h
            WHERE h.value IN (SELECT w.value FROM json_each(write) w)));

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
