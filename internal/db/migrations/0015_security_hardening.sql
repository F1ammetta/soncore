-- 0015_security_hardening.sql — per-user annotations, session revocation, and
-- a supporting index for library pruning.
--
-- Stars and ratings are per authenticated user (Subsonic contract). The global
-- columns on tracks/albums/artists are kept for compatibility and as a legacy
-- fallback, but reads and writes go through user_annotations.
CREATE TABLE user_annotations (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,          -- track | album | artist
    item_id    TEXT NOT NULL,
    rating     INTEGER NOT NULL DEFAULT 0,
    starred_at INTEGER,
    PRIMARY KEY (user_id, kind, item_id)
);
CREATE INDEX idx_user_annotations_item ON user_annotations(kind, item_id);
CREATE INDEX idx_user_annotations_starred ON user_annotations(user_id, kind, starred_at);

-- Preserve existing global stars/ratings by attributing them to the first
-- admin. Other accounts start with an empty personal view.
INSERT INTO user_annotations (user_id, kind, item_id, rating, starred_at)
SELECT (SELECT id FROM users WHERE is_admin = 1 ORDER BY created_at, id LIMIT 1),
       'track', id, rating, starred_at
FROM tracks
WHERE (starred_at IS NOT NULL OR rating > 0)
  AND EXISTS (SELECT 1 FROM users WHERE is_admin = 1);

INSERT INTO user_annotations (user_id, kind, item_id, rating, starred_at)
SELECT (SELECT id FROM users WHERE is_admin = 1 ORDER BY created_at, id LIMIT 1),
       'album', id, 0, starred_at
FROM albums
WHERE starred_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM users WHERE is_admin = 1);

INSERT INTO user_annotations (user_id, kind, item_id, rating, starred_at)
SELECT (SELECT id FROM users WHERE is_admin = 1 ORDER BY created_at, id LIMIT 1),
       'artist', id, 0, starred_at
FROM artists
WHERE starred_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM users WHERE is_admin = 1);

-- Password changes and account disablement bump this counter; a session token
-- carrying an older value is rejected immediately instead of living out its TTL.
ALTER TABLE users ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;

-- The tracks FK cascade and library pruning both scan playlist_items by track.
CREATE INDEX idx_playlist_items_track ON playlist_items(track_id);

-- The last time a client reported this play, separate from its start. It lets
-- future duplicate-report logic tell a fresh report from a stale event without
-- losing the original start timestamp.
ALTER TABLE playback_events ADD COLUMN last_report_at INTEGER NOT NULL DEFAULT 0;
UPDATE playback_events SET last_report_at = started_at WHERE last_report_at = 0;

-- Album artist is distinct from the track artist on compilations and features.
-- The scanner already derives it; store it so getSong/getAlbum agree.
ALTER TABLE tracks ADD COLUMN album_artist_id TEXT REFERENCES artists(id);
UPDATE tracks SET album_artist_id = (SELECT artist_id FROM albums WHERE albums.id = tracks.album_id)
WHERE album_artist_id IS NULL;
CREATE INDEX idx_tracks_album_artist ON tracks(album_artist_id);
