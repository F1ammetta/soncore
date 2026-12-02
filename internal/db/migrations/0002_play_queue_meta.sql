-- 0002_play_queue_meta.sql — remember the queue cursor for Symfonium.
--
-- play_queue stores the ordered track list; this table stores which entry was
-- current and the playback position, which is what savePlayQueue's `current`
-- and `position` parameters describe.

CREATE TABLE play_queue_meta (
    user_id       TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    current_index INTEGER NOT NULL DEFAULT 0,
    position_ms   INTEGER NOT NULL DEFAULT 0,
    changed_at    INTEGER NOT NULL
);
