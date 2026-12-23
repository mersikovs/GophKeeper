CREATE TABLE users (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    login             TEXT     NOT NULL UNIQUE,
    kdf_salt          TEXT     NOT NULL DEFAULT '',
    protected_sym_key TEXT     NOT NULL DEFAULT '',
    server_user_id    INTEGER  NOT NULL DEFAULT 0,
    created           DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE entries (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id        INTEGER  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind           TEXT     NOT NULL DEFAULT 'text',
    title          TEXT     NOT NULL,
    payload        BLOB     NOT NULL,
    metadata       TEXT     NOT NULL DEFAULT '{}',
    sync_id        TEXT     NOT NULL CHECK (sync_id <> ''),
    server_version INTEGER  NOT NULL DEFAULT 0,
    change_seq     INTEGER  NOT NULL DEFAULT 0,
    dirty          INTEGER  NOT NULL DEFAULT 1 CHECK (dirty IN (0, 1)),
    deleted        INTEGER  NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1)),
    blob_id        TEXT     NOT NULL DEFAULT '',
    created        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, sync_id)
);

CREATE INDEX idx_entries_dirty ON entries(user_id) WHERE dirty = 1;

CREATE TABLE activity_log (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    action     TEXT     NOT NULL,
    entry_kind TEXT     NOT NULL DEFAULT '',
    created    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_activity_log_user ON activity_log(user_id, id);

CREATE TABLE sync_state (
    user_id         INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    last_pulled_seq INTEGER  NOT NULL DEFAULT 0,
    last_sync_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
