-- 0008_embedding_staleness.sql — embeddings follow the file, like everything else.
--
-- The 0006 trigger drops features and acoustic vectors when a file changes, but
-- embeddings were left behind: a replaced file kept the embedding of the old
-- audio, which is worse than having none (it silently matches the wrong sound).
--
-- The analyzer also skips re-embedding when a row already exists, so this
-- trigger is what guarantees correctness after an edit.

CREATE TRIGGER trg_tracks_embedding_stale
AFTER UPDATE OF file_mtime ON tracks
WHEN OLD.file_mtime <> NEW.file_mtime
BEGIN
    DELETE FROM track_vectors_embed WHERE track_id = NEW.id;
    DELETE FROM track_embeddings WHERE track_id = NEW.id;
END;
