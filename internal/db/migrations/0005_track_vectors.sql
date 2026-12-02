-- 0005_track_vectors.sql — sqlite-vec kNN index over audio features.
--
-- `track_vectors.embedding` is a fixed-width vector derived from
-- track_audio_features (see internal/similar). Keeping it in a vec0 virtual
-- table gives constant-time kNN without a second service.
--
-- vec0 tables are not covered by foreign keys, so deletion is wired with
-- triggers: a removed track or a removed feature row removes its vector.
-- (Verified: DELETE inside a trigger works against a vec0 table, and vec0
-- creation works inside the migration transaction.)

-- NOTE: 0006 immediately recreates this table at FLOAT[22] after adding the
-- timbre descriptor. Kept as-is because migrations are append-only; a fresh
-- database runs 0005 then 0006.

CREATE VIRTUAL TABLE IF NOT EXISTS track_vectors USING vec0(
    track_id  TEXT PRIMARY KEY,
    embedding FLOAT[14]
);

CREATE TRIGGER trg_tracks_delete_vector
AFTER DELETE ON tracks
BEGIN
    DELETE FROM track_vectors WHERE track_id = OLD.id;
END;

CREATE TRIGGER trg_features_delete_vector
AFTER DELETE ON track_audio_features
BEGIN
    DELETE FROM track_vectors WHERE track_id = OLD.track_id;
END;
