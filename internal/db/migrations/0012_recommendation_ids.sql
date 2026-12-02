-- Generated playlists must keep their id across regeneration, including when a
-- key disappears for a refresh and later returns. Clients (Symfonium) import
-- server playlists by id; minting a new id on return leaves stale copies behind.
--
-- The recommendation row and the playlist may be deleted, but this mapping is
-- kept so the same key always maps back to the same playlist id.
CREATE TABLE recommendation_playlist_ids (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    key         TEXT NOT NULL,
    playlist_id TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (user_id, kind, key)
);
