-- 0014_client_safe_ids.sql — ids a client can put in a D-Bus object path.
--
-- Linux clients build an MPRIS object path per track from the song id
-- (Feishin: `track/<id>`). A D-Bus path element may only contain
-- [A-Za-z0-9_] and must not begin with a digit, so a hyphenated UUID like
-- "03686c18-d8d8-5bbf-8685-f6413e2b3d4b" is illegal: the broker drops the
-- client's whole bus connection ("sent a message with an invalid body"), which
-- takes playback down with it.
--
-- Ids are now one kind letter plus the 32 hex digits of the UUID:
--   t… track   a… album   r… artist   p… playlist   m… mix   i… radio   c… chat
--
-- The rewrite is deterministic ('t' || uuid without hyphens), which is exactly
-- what the scanner now derives from the same stable keys, so the next scan
-- finds the rows it already created instead of duplicating the library.
--
-- Child rows point at their parents by id, and parent keys change here, so the
-- checks are deferred to commit: every statement runs, then SQLite validates
-- the whole graph at once.

PRAGMA defer_foreign_keys = ON;

-- vec0 tables cannot be UPDATE'd in place: copy the index, clear it, reinsert
-- with the new keys. Both search spaces are preserved, so no track is
-- re-analysed.
CREATE TEMP TABLE ids_vec AS SELECT track_id AS id, embedding AS emb FROM track_vectors;
DELETE FROM track_vectors WHERE track_id IN (SELECT id FROM ids_vec);
INSERT INTO track_vectors (track_id, embedding)
    SELECT CASE WHEN id LIKE '%-%' THEN 't' || replace(id, '-', '') ELSE id END, emb
    FROM ids_vec;
DROP TABLE ids_vec;

CREATE TEMP TABLE ids_vec_embed AS SELECT track_id AS id, embedding AS emb FROM track_vectors_embed;
DELETE FROM track_vectors_embed WHERE track_id IN (SELECT id FROM ids_vec_embed);
INSERT INTO track_vectors_embed (track_id, embedding)
    SELECT CASE WHEN id LIKE '%-%' THEN 't' || replace(id, '-', '') ELSE id END, emb
    FROM ids_vec_embed;
DROP TABLE ids_vec_embed;

-- Library objects.
UPDATE artists SET id = 'r' || replace(id, '-', '') WHERE id LIKE '%-%';
UPDATE albums  SET id = 'a' || replace(id, '-', '') WHERE id LIKE '%-%';
UPDATE tracks  SET id = 't' || replace(id, '-', '') WHERE id LIKE '%-%';

-- Everything that points at them.
UPDATE albums SET artist_id = 'r' || replace(artist_id, '-', '') WHERE artist_id LIKE '%-%';
UPDATE tracks SET album_id  = 'a' || replace(album_id, '-', '')  WHERE album_id LIKE '%-%';
UPDATE tracks SET artist_id = 'r' || replace(artist_id, '-', '') WHERE artist_id LIKE '%-%';

UPDATE track_audio_features SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE track_embeddings     SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE track_lyrics         SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE playback_events      SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE play_queue           SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE now_playing          SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';
UPDATE bookmarks            SET track_id = 't' || replace(track_id, '-', '') WHERE track_id LIKE '%-%';

-- Playlists, mixes, saved mixes' id lists (stored as JSON arrays).
UPDATE playlists SET id = 'p' || replace(id, '-', '') WHERE id LIKE '%-%';
UPDATE playlist_items SET track_id    = 't' || replace(track_id, '-', '')    WHERE track_id LIKE '%-%';
UPDATE playlist_items SET playlist_id = 'p' || replace(playlist_id, '-', '') WHERE playlist_id LIKE '%-%';
UPDATE recommendation_playlists   SET playlist_id = 'p' || replace(playlist_id, '-', '') WHERE playlist_id LIKE '%-%';
UPDATE recommendation_playlist_ids SET playlist_id = 'p' || replace(playlist_id, '-', '') WHERE playlist_id LIKE '%-%';

UPDATE smart_mixes SET id = 'm' || replace(id, '-', '') WHERE id LIKE '%-%';
UPDATE playlists SET smart_mix_id = 'm' || replace(smart_mix_id, '-', '') WHERE smart_mix_id LIKE '%-%';

UPDATE smart_mixes
SET cached_track_ids = COALESCE((
        SELECT json_group_array('t' || replace(value, '-', ''))
        FROM json_each(smart_mixes.cached_track_ids)
    ), '[]')
WHERE cached_track_ids LIKE '%-%';

UPDATE smart_mixes
SET seed_artist_ids = COALESCE((
        SELECT json_group_array('r' || replace(value, '-', ''))
        FROM json_each(smart_mixes.seed_artist_ids)
    ), '[]')
WHERE seed_artist_ids LIKE '%-%';

UPDATE smart_mixes
SET include_artist_ids = COALESCE((
        SELECT json_group_array('r' || replace(value, '-', ''))
        FROM json_each(smart_mixes.include_artist_ids)
    ), '[]')
WHERE include_artist_ids LIKE '%-%';

-- Newer, user-owned rows (ids only, no references).
UPDATE radio_stations SET id = 'i' || replace(id, '-', '') WHERE id LIKE '%-%';
UPDATE chat_messages  SET id = 'c' || replace(id, '-', '') WHERE id LIKE '%-%';
