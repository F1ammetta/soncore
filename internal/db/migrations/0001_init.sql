-- 0001_init.sql — core schema for Milestone 1.
--
-- IDs are deterministic UUIDv5 strings derived from stable keys (relative file
-- path, artist name, album key) so rescans never churn client-side caches.

CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_enc  BLOB,             -- AES-256-GCM sealed plaintext for Subsonic token auth
    password_hash TEXT,             -- Argon2id encoded hash for the Web UI
    is_admin      INTEGER NOT NULL DEFAULT 0,
    enabled       INTEGER NOT NULL DEFAULT 1,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

CREATE TABLE api_keys (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    key_hash     TEXT NOT NULL UNIQUE,   -- sha256 hex of the presented key
    key_prefix   TEXT NOT NULL,          -- first 8 chars, for display only
    scopes       TEXT NOT NULL DEFAULT 'subsonic',
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    revoked_at   INTEGER
);
CREATE INDEX idx_api_keys_user ON api_keys(user_id);

CREATE TABLE music_folders (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    path TEXT NOT NULL UNIQUE
);

CREATE TABLE artists (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    sort_name  TEXT NOT NULL DEFAULT '',
    mbz_id     TEXT,
    cover_art  TEXT,
    starred_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_artists_name ON artists(name COLLATE NOCASE);

CREATE TABLE albums (
    id          TEXT PRIMARY KEY,
    artist_id   TEXT REFERENCES artists(id) ON DELETE SET NULL,
    name        TEXT NOT NULL,
    sort_name   TEXT NOT NULL DEFAULT '',
    year        INTEGER,
    genre       TEXT NOT NULL DEFAULT '',
    mbz_id      TEXT,
    release_type TEXT NOT NULL DEFAULT '',
    cover_art   TEXT,
    starred_at  INTEGER,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_albums_artist ON albums(artist_id);
CREATE INDEX idx_albums_name ON albums(name COLLATE NOCASE);
CREATE INDEX idx_albums_year ON albums(year);
CREATE INDEX idx_albums_genre ON albums(genre COLLATE NOCASE);

CREATE TABLE tracks (
    id                  TEXT PRIMARY KEY,
    album_id            TEXT REFERENCES albums(id) ON DELETE CASCADE,
    artist_id           TEXT REFERENCES artists(id) ON DELETE SET NULL,
    title               TEXT NOT NULL,
    sort_title          TEXT NOT NULL DEFAULT '',
    track_number        INTEGER NOT NULL DEFAULT 0,
    disc_number         INTEGER NOT NULL DEFAULT 1,
    year                INTEGER,
    genre               TEXT NOT NULL DEFAULT '',
    duration_ms         INTEGER NOT NULL DEFAULT 0,
    bitrate             INTEGER NOT NULL DEFAULT 0,
    sample_rate         INTEGER NOT NULL DEFAULT 0,
    channels            INTEGER NOT NULL DEFAULT 0,
    bit_depth           INTEGER NOT NULL DEFAULT 0,
    format              TEXT NOT NULL DEFAULT '',
    file_path           TEXT NOT NULL UNIQUE,
    file_mtime          INTEGER NOT NULL DEFAULT 0,
    file_size           INTEGER NOT NULL DEFAULT 0,
    content_hash        TEXT,
    replaygain_track_db REAL,
    replaygain_album_db REAL,
    peak                REAL,
    play_count          INTEGER NOT NULL DEFAULT 0,
    skip_count          INTEGER NOT NULL DEFAULT 0,
    last_played_at      INTEGER,
    rating              INTEGER NOT NULL DEFAULT 0,
    starred_at          INTEGER,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
CREATE INDEX idx_tracks_album ON tracks(album_id);
CREATE INDEX idx_tracks_artist ON tracks(artist_id);
CREATE INDEX idx_tracks_title ON tracks(title COLLATE NOCASE);
CREATE INDEX idx_tracks_genre ON tracks(genre COLLATE NOCASE);
CREATE INDEX idx_tracks_starred ON tracks(starred_at);
CREATE INDEX idx_tracks_played ON tracks(last_played_at);

-- Deep analysis output (Milestone 2 fills this via the Rust FFI).
CREATE TABLE track_audio_features (
    track_id       TEXT PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    bpm            REAL,
    musical_key    TEXT,            -- Camelot wheel, e.g. "8A"
    key_confidence REAL,
    lufs_integrated REAL,
    dynamic_range  REAL,
    energy         REAL,
    brightness     REAL,
    acousticness   REAL,
    vocal_presence REAL,
    analyzer       TEXT NOT NULL DEFAULT 'soncore-dsp',
    analyzed_at    INTEGER
);

-- Embeddings land here in Milestone 3. Kept as a plain table for now so the
-- schema is stable; a sqlite-vec `vec0` virtual table is added alongside it.
CREATE TABLE track_embeddings (
    track_id       TEXT PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    clap_embedding BLOB,
    mert_embedding BLOB,
    updated_at     INTEGER
);

CREATE TABLE track_lyrics (
    track_id       TEXT PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    source         TEXT NOT NULL,        -- embedded|sidecar|lrclib|netease|qq
    language       TEXT NOT NULL DEFAULT '',
    is_synced      INTEGER NOT NULL DEFAULT 0,
    structured_json TEXT,
    plain_text     TEXT,
    fetched_at     INTEGER NOT NULL,
    negative_until INTEGER              -- negative-cache TTL
);

CREATE TABLE playback_events (
    id                TEXT PRIMARY KEY,
    user_id           TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id          TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    started_at        INTEGER NOT NULL,
    played_ms         INTEGER NOT NULL DEFAULT 0,
    track_duration_ms INTEGER NOT NULL DEFAULT 0,
    completion_ratio  REAL NOT NULL DEFAULT 0,
    was_skipped       INTEGER NOT NULL DEFAULT 0,
    session_id        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_playback_user_time ON playback_events(user_id, started_at DESC);
CREATE INDEX idx_playback_track ON playback_events(track_id);

CREATE TABLE smart_mixes (
    id                   TEXT PRIMARY KEY,
    user_id              TEXT REFERENCES users(id) ON DELETE CASCADE,
    name                 TEXT NOT NULL,
    prompt_text          TEXT NOT NULL DEFAULT '',
    seed_artist_ids      TEXT NOT NULL DEFAULT '[]',
    include_artist_ids   TEXT NOT NULL DEFAULT '[]',
    energy_min           REAL,
    energy_max           REAL,
    bpm_min              REAL,
    bpm_max              REAL,
    diversity_factor     REAL NOT NULL DEFAULT 0.5,
    refresh_interval_mins INTEGER NOT NULL DEFAULT 0,
    cached_track_ids     TEXT NOT NULL DEFAULT '[]',
    updated_at           INTEGER NOT NULL
);

CREATE TABLE playlists (
    id          TEXT PRIMARY KEY,
    user_id     TEXT REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    comment     TEXT NOT NULL DEFAULT '',
    is_dynamic  INTEGER NOT NULL DEFAULT 0,
    smart_mix_id TEXT REFERENCES smart_mixes(id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE playlist_items (
    playlist_id TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    track_id    TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    PRIMARY KEY (playlist_id, position)
);

CREATE TABLE play_queue (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    track_id    TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, position)
);

CREATE TABLE now_playing (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id   TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    position_ms INTEGER NOT NULL DEFAULT 0,
    client     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, track_id)
);

-- Single-row scan state consumed by getScanStatus.
CREATE TABLE scan_state (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    scanning    INTEGER NOT NULL DEFAULT 0,
    count       INTEGER NOT NULL DEFAULT 0,
    last_scan   INTEGER,
    started_at  INTEGER,
    current     TEXT NOT NULL DEFAULT '',
    error       TEXT NOT NULL DEFAULT ''
);

INSERT INTO scan_state (id) VALUES (1);
