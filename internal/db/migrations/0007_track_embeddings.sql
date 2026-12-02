-- 0007_track_embeddings.sql — CLAP audio embeddings alongside acoustic vectors.
--
-- Two search spaces now exist:
--   track_vectors       22-d hand-crafted acoustic descriptors (always present)
--   track_vectors_embed 512-d CLAP audio embeddings (present when a model is
--                       configured and the track has been embedded)
--
-- Similarity prefers the embedding space when the seed has an embedding and
-- falls back to the acoustic space otherwise. Keeping them separate means an
-- operator can enable embeddings later, or drop them, without invalidating
-- acoustic analysis.

ALTER TABLE track_embeddings ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE track_embeddings ADD COLUMN dim INTEGER NOT NULL DEFAULT 0;

CREATE VIRTUAL TABLE IF NOT EXISTS track_vectors_embed USING vec0(
    track_id  TEXT PRIMARY KEY,
    embedding FLOAT[512]
);

CREATE TRIGGER trg_tracks_delete_embedding
AFTER DELETE ON tracks
BEGIN
    DELETE FROM track_vectors_embed WHERE track_id = OLD.id;
END;

CREATE INDEX idx_track_embeddings_model ON track_embeddings(model);
