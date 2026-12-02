-- 0004_features_staleness_trigger.sql — keep analysis in sync with the file.
--
-- When a track's file changes (mtime moves), its cached analysis is stale.
-- Deleting the row here means the analyzer's backfill will pick it up even if
-- the enqueue from the scan was dropped because the queue was full.

CREATE TRIGGER trg_tracks_features_stale
AFTER UPDATE OF file_mtime ON tracks
WHEN OLD.file_mtime <> NEW.file_mtime
BEGIN
    DELETE FROM track_audio_features WHERE track_id = NEW.id;
END;
