-- Internet radio stations and playback bookmarks: the two client-facing
-- features that needed storage for full OpenSubsonic coverage.
CREATE TABLE radio_stations (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    stream_url    TEXT NOT NULL,
    home_page_url TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL
);
CREATE INDEX idx_radio_stations_user ON radio_stations(user_id);

-- One resume point per (user, track): clients upsert on create.
CREATE TABLE bookmarks (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id    TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    position_ms INTEGER NOT NULL,
    comment     TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (user_id, track_id)
);

-- Subsonic chat is deprecated but still part of the API surface; a small table
-- keeps addChatMessage/getChatMessages honest instead of fake.
CREATE TABLE chat_messages (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    message    TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_chat_messages_created ON chat_messages(created_at);
