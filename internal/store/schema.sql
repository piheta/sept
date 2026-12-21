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
    secret    BLOB NOT NULL,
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

-- Nodes that servers moved away from. Members who were offline look for the server
-- there first, so its owner leaves word. "told" is the id of the entry they left.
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
