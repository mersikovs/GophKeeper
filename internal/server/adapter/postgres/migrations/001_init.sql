CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    login         TEXT NOT NULL UNIQUE,
    opaque_record BYTEA NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_sessions_user ON sessions(user_id);

CREATE SEQUENCE sync_change_seq;

CREATE TABLE sync_records (
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    record_id   TEXT NOT NULL,
    version     BIGINT NOT NULL,
    change_seq  BIGINT NOT NULL,
    ciphertext  BYTEA NOT NULL,
    deleted     BOOLEAN NOT NULL DEFAULT FALSE,
    blob_id     TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, record_id)
);

CREATE INDEX idx_sync_records_pull ON sync_records(user_id, change_seq);

CREATE TABLE file_blobs (
    user_id        BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    blob_id        TEXT NOT NULL,
    size           BIGINT NOT NULL,
    retired_at_seq BIGINT NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, blob_id)
);

CREATE TABLE devices (
    device_id        TEXT NOT NULL,
    user_id          BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    last_applied_seq BIGINT NOT NULL DEFAULT 0,
    last_seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at       TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, device_id)
);

CREATE INDEX idx_devices_user_active
    ON devices(user_id, last_applied_seq)
    WHERE revoked_at IS NULL;

CREATE TABLE opaque_login_pending (
    exchange_id    TEXT PRIMARY KEY,
    login          TEXT NOT NULL DEFAULT '',
    client_ip      TEXT NOT NULL DEFAULT '',
    user_id        BIGINT NOT NULL DEFAULT 0,
    client_mac     BYTEA NOT NULL,
    session_secret BYTEA NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_opaque_login_pending_expires
    ON opaque_login_pending(expires_at);

CREATE INDEX idx_opaque_login_pending_login
    ON opaque_login_pending(login, expires_at);

CREATE INDEX idx_opaque_login_pending_client_ip
    ON opaque_login_pending(client_ip, expires_at);
