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
    name      TEXT NOT NULL,
    name_ord  TEXT NOT NULL DEFAULT '',
    node      TEXT NOT NULL,            -- where it is now
    node_ord  TEXT NOT NULL DEFAULT '', -- of the entry that moved it there, if it ever moved
    owner     TEXT NOT NULL,
    secret    BLOB NOT NULL,            -- the first, which the id comes from
    key       BLOB,                     -- the one it uses now, once the owner replaced that. NULL if we got no copy
    key_n     INTEGER NOT NULL DEFAULT 0, -- how often they did, and the rest of invite.Key
    key_at    INTEGER NOT NULL DEFAULT 0,
    key_sig   BLOB,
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
    PRIMARY KEY (server, key)
) WITHOUT ROWID;

-- The source of truth: everything members ever wrote, signed. The tables below
-- are derived from it and only exist to make reading fast. Where entries replace
-- each other, "ord" decides which one counts (see Entry.order). "unsent" says what
-- the node still has to get, see node.go.
CREATE TABLE IF NOT EXISTS entries (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id     TEXT NOT NULL,
    author TEXT NOT NULL,
    at     INTEGER NOT NULL,
    body   BLOB NOT NULL,
    sig    BLOB NOT NULL,
    unsent INTEGER NOT NULL DEFAULT 0,
    UNIQUE (server, id)
);
CREATE INDEX IF NOT EXISTS entries_by_time ON entries (server, author, at);
CREATE INDEX IF NOT EXISTS entries_waiting ON entries (server, unsent, at) WHERE unsent;
DROP INDEX IF EXISTS entries_unsent;

CREATE TABLE IF NOT EXISTS channels (
    server   TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    id       TEXT NOT NULL,
    ord      TEXT NOT NULL,
    name     TEXT NOT NULL,
    kind     TEXT NOT NULL,
    created  INTEGER NOT NULL,
    deleted  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server, id)
) WITHOUT ROWID;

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

-- Edits and deletions (text is NULL). Kept apart from messages because they can
-- arrive before the message they change.
CREATE TABLE IF NOT EXISTS revisions (
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    message TEXT NOT NULL,
    author  TEXT NOT NULL,
    ord     TEXT NOT NULL,
    text    TEXT,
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

-- What members show of themselves, like own_profile.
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

-- What the owner set about a server, like its icon. See parts.go.
CREATE TABLE IF NOT EXISTS server_parts (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    part   TEXT NOT NULL,
    ord    TEXT NOT NULL,
    value  TEXT NOT NULL,
    data   BLOB,
    file   BLOB,
    PRIMARY KEY (server, part)
);

CREATE TABLE IF NOT EXISTS reads (
    server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    channel TEXT NOT NULL,
    arrival INTEGER NOT NULL,
    PRIMARY KEY (server, channel)
) WITHOUT ROWID;

-- Rooms that our own servers moved out of, to another node or because of a new key.
-- Members who were offline look for the server there first, so we leave word: "word"
-- is the entry that says where it went, and "told" when we last left that there.
CREATE TABLE IF NOT EXISTS left_rooms (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    node   TEXT NOT NULL,
    key    BLOB NOT NULL, -- the secret that it used there
    at     INTEGER NOT NULL,
    word   TEXT NOT NULL,
    told   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server, node, key)
) WITHOUT ROWID;

-- What there was instead of left_rooms before version 6, see prepare. It stays for a
-- release, for those who go back to the one before.
CREATE TABLE IF NOT EXISTS left_nodes (
    server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    node   TEXT NOT NULL,
    at     INTEGER NOT NULL,
    told   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (server, node)
) WITHOUT ROWID;

-- Where we last reached people directly, so that we find each other again when no
-- node can help. "list" has addresses with ports, separated by spaces. Empty
-- unless direct connections are turned on.
CREATE TABLE IF NOT EXISTS addresses (
    key  TEXT PRIMARY KEY,
    list TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

-- People whose private chats we turned down. Knocks from them are ignored, until we
-- write to them ourselves.
CREATE TABLE IF NOT EXISTS declined (
    key TEXT PRIMARY KEY
) WITHOUT ROWID;
