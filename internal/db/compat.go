package db

import (
	"context"
	"database/sql"
	"fmt"
)

// RadioStation is a user-defined internet radio stream.
type RadioStation struct {
	ID          string
	UserID      string
	Name        string
	StreamURL   string
	HomePageURL string
	CreatedAt   int64
}

// ListRadioStations returns the caller's stations, newest first.
func (d *DB) ListRadioStations(ctx context.Context, userID string) ([]RadioStation, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, user_id, name, stream_url, home_page_url, created_at
		FROM radio_stations WHERE user_id = ? ORDER BY created_at DESC, name`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing radio stations: %w", err)
	}
	defer rows.Close()

	var out []RadioStation
	for rows.Next() {
		var st RadioStation
		if err := rows.Scan(&st.ID, &st.UserID, &st.Name, &st.StreamURL, &st.HomePageURL, &st.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// CreateRadioStation stores a station for the user.
func (d *DB) CreateRadioStation(ctx context.Context, st RadioStation) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO radio_stations (id, user_id, name, stream_url, home_page_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		st.ID, st.UserID, st.Name, st.StreamURL, st.HomePageURL, st.CreatedAt)
	if err != nil {
		return fmt.Errorf("creating radio station: %w", err)
	}
	return nil
}

// UpdateRadioStation rewrites a station the user owns. A station belonging to
// somebody else is reported as missing, never modified.
func (d *DB) UpdateRadioStation(ctx context.Context, st RadioStation) error {
	res, err := d.ExecContext(ctx, `
		UPDATE radio_stations SET name = ?, stream_url = ?, home_page_url = ?
		WHERE id = ? AND user_id = ?`,
		st.Name, st.StreamURL, st.HomePageURL, st.ID, st.UserID)
	if err != nil {
		return fmt.Errorf("updating radio station: %w", err)
	}
	return requireRow(res)
}

// DeleteRadioStation removes a station the user owns.
func (d *DB) DeleteRadioStation(ctx context.Context, userID, id string) error {
	res, err := d.ExecContext(ctx,
		`DELETE FROM radio_stations WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("deleting radio station: %w", err)
	}
	return requireRow(res)
}

// Bookmark is a saved playback position with its track.
type Bookmark struct {
	Track      Track
	PositionMS int64
	Comment    string
	CreatedAt  int64
}

// ListBookmarks returns every resume point for the user, newest first.
func (d *DB) ListBookmarks(ctx context.Context, userID string) ([]Bookmark, error) {
	tracks, err := d.queryTracks(ctx, trackSelect+`
		JOIN bookmarks b ON b.track_id = t.id
		WHERE b.user_id = ?
		ORDER BY b.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		byID[t.ID] = t
	}

	rows, err := d.QueryContext(ctx, `
		SELECT track_id, position_ms, comment, created_at
		FROM bookmarks WHERE user_id = ? ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing bookmarks: %w", err)
	}
	defer rows.Close()

	out := make([]Bookmark, 0, len(tracks))
	for rows.Next() {
		var id string
		var b Bookmark
		if err := rows.Scan(&id, &b.PositionMS, &b.Comment, &b.CreatedAt); err != nil {
			return nil, err
		}
		track, ok := byID[id]
		if !ok {
			continue // track pruned between the two queries
		}
		b.Track = track
		out = append(out, b)
	}
	return out, rows.Err()
}

// UpsertBookmark creates or moves a resume point.
func (d *DB) UpsertBookmark(ctx context.Context, userID, trackID string, positionMS int64, comment string, now int64) error {
	if positionMS < 0 {
		positionMS = 0
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO bookmarks (user_id, track_id, position_ms, comment, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, track_id) DO UPDATE SET position_ms = excluded.position_ms,
			comment = excluded.comment, updated_at = excluded.updated_at`,
		userID, trackID, positionMS, comment, now, now)
	if err != nil {
		return fmt.Errorf("saving bookmark: %w", err)
	}
	return nil
}

// DeleteBookmark removes one resume point. A missing row is not an error: the
// end state the client asked for is already true.
func (d *DB) DeleteBookmark(ctx context.Context, userID, trackID string) error {
	if _, err := d.ExecContext(ctx,
		`DELETE FROM bookmarks WHERE user_id = ? AND track_id = ?`, userID, trackID); err != nil {
		return fmt.Errorf("deleting bookmark: %w", err)
	}
	return nil
}

// requireRow maps "no rows affected" to ErrNotFound.
func requireRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ChatMessage is one entry of the deprecated Subsonic chat.
type ChatMessage struct {
	ID        string
	UserID    string
	Username  string
	Message   string
	CreatedAt int64
}

// AddChatMessage stores a chat entry.
func (d *DB) AddChatMessage(ctx context.Context, m ChatMessage) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO chat_messages (id, user_id, message, created_at) VALUES (?, ?, ?, ?)`,
		m.ID, m.UserID, m.Message, m.CreatedAt)
	if err != nil {
		return fmt.Errorf("adding chat message: %w", err)
	}
	return nil
}

// ListChatMessages returns messages newer than `since`, oldest first.
func (d *DB) ListChatMessages(ctx context.Context, since int64, limit int) ([]ChatMessage, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := d.QueryContext(ctx, `
		SELECT c.id, c.user_id, COALESCE(u.username, ''), c.message, c.created_at
		FROM chat_messages c LEFT JOIN users u ON u.id = c.user_id
		WHERE c.created_at >= ? ORDER BY c.created_at LIMIT ?`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("listing chat messages: %w", err)
	}
	defer rows.Close()

	var out []ChatMessage
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.UserID, &m.Username, &m.Message, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
