-- 0010_recommendations.sql — auto-generated recommendation playlists.
--
-- Each row owns a real playlist (always materialised, because the point is to
-- consume it in a client). Regeneration rewrites the playlist items in place,
-- so a client sees the same playlist id with fresh contents after a sync.

CREATE TABLE recommendation_playlists (
    id                    TEXT PRIMARY KEY,
    user_id               TEXT REFERENCES users(id) ON DELETE CASCADE,
    kind                  TEXT NOT NULL,              -- cluster | rediscover | fresh
    key                   TEXT NOT NULL,              -- stable within kind
    name                  TEXT NOT NULL,
    playlist_id           TEXT REFERENCES playlists(id) ON DELETE SET NULL,
    track_count           INTEGER NOT NULL DEFAULT 0,
    refresh_interval_mins INTEGER NOT NULL DEFAULT 1440,
    generated_at          INTEGER NOT NULL,
    UNIQUE (user_id, kind, key)
);
CREATE INDEX idx_recommendations_user ON recommendation_playlists(user_id);
