-- 0009_playback_counted.sql — make play counting idempotent.
--
-- Clients may send both a scrobble (Subsonic) and a reportPlayback (OpenSubsonic)
-- for the same play, and our own UI sends a now-playing ping plus a stopped
-- report. Counting every message would double play_count and split one play
-- across two history rows.
--
-- `counted` marks the event that already moved the counters. Existing rows
-- default to 1 so an upgrade never re-counts old history.

ALTER TABLE playback_events ADD COLUMN counted INTEGER NOT NULL DEFAULT 1;

CREATE INDEX idx_playback_open ON playback_events(user_id, track_id, started_at);
