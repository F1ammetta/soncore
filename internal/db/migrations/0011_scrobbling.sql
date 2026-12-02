-- Per-user external scrobbling. The session key is sealed with the server
-- secret: it grants posting rights to the user's Last.fm account.
CREATE TABLE scrobbler_accounts (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    service     TEXT NOT NULL,
    username    TEXT NOT NULL,
    session_key BLOB NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (user_id, service)
);

-- Short-lived tokens that tie a Last.fm auth callback to the user who started
-- it. The browser is redirected from last.fm, so the session cookie is not
-- sent (SameSite=Strict) and the token is the only identity.
CREATE TABLE scrobbler_auth_tokens (
    token      TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    used_at    INTEGER
);
CREATE INDEX idx_scrobbler_auth_tokens_created ON scrobbler_auth_tokens(created_at);

-- Outbound scrobbles waiting to be delivered. Retries use exponential backoff
-- so an outage does not lose plays or hammer the provider.
CREATE TABLE scrobble_queue (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    service      TEXT NOT NULL,
    artist       TEXT NOT NULL,
    title        TEXT NOT NULL,
    album        TEXT,
    duration_sec INTEGER NOT NULL DEFAULT 0,
    started_at   INTEGER NOT NULL,
    attempts     INTEGER NOT NULL DEFAULT 0,
    next_try_at  INTEGER NOT NULL,
    created_at   INTEGER NOT NULL
);
CREATE INDEX idx_scrobble_queue_due ON scrobble_queue(next_try_at);
