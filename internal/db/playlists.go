package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Playlist is a user playlist with derived totals.
type Playlist struct {
	ID         string
	Name       string
	Comment    string
	Owner      string
	IsDynamic  bool
	SongCount  int
	DurationMS int64
	CreatedAt  int64
	UpdatedAt  int64
	// Generated marks a recommendation playlist. Clients should treat it as
	// read-only and may cache it until its refresh interval elapses.
	Generated           bool
	RefreshIntervalMins int
	GeneratedAt         int64
}

// TouchPlaylist moves updated_at. Replacing a playlist's cover changes what
// clients should show, and a client that caches artwork per playlist only
// notices through the `changed` timestamp.
func (d *DB) TouchPlaylist(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `UPDATE playlists SET updated_at = ? WHERE id = ?`, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("touch playlist: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPlaylists returns a user's playlists (or all when userID is empty).
func (d *DB) ListPlaylists(ctx context.Context, userID string) ([]Playlist, error) {
	q := `
		SELECT p.id, p.name, p.comment, COALESCE(u.username, ''), p.is_dynamic,
		       (SELECT COUNT(*) FROM playlist_items i WHERE i.playlist_id = p.id),
		       (SELECT COALESCE(SUM(t.duration_ms), 0) FROM playlist_items i
		          JOIN tracks t ON t.id = i.track_id WHERE i.playlist_id = p.id),
		       p.created_at, p.updated_at,
		       CASE WHEN r.id IS NOT NULL THEN 1 ELSE 0 END,
		       COALESCE(r.refresh_interval_mins, 0),
		       COALESCE(r.generated_at, 0)
		FROM playlists p
		LEFT JOIN users u ON u.id = p.user_id
		LEFT JOIN recommendation_playlists r ON r.playlist_id = p.id`
	var args []any
	if userID != "" {
		q += ` WHERE p.user_id = ?`
		args = append(args, userID)
	}
	q += ` ORDER BY p.name COLLATE NOCASE`

	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Playlist
	for rows.Next() {
		var (
			p         Playlist
			generated int
		)
		if err := rows.Scan(&p.ID, &p.Name, &p.Comment, &p.Owner, &p.IsDynamic,
			&p.SongCount, &p.DurationMS, &p.CreatedAt, &p.UpdatedAt,
			&generated, &p.RefreshIntervalMins, &p.GeneratedAt); err != nil {
			return nil, err
		}
		p.Generated = generated != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPlaylist loads one playlist and its tracks in order.
func (d *DB) GetPlaylist(ctx context.Context, id string) (*Playlist, []Track, error) {
	var p Playlist
	var generated int
	err := d.QueryRowContext(ctx, `
		SELECT p.id, p.name, p.comment, COALESCE(u.username, ''), p.is_dynamic,
		       p.created_at, p.updated_at,
		       CASE WHEN r.id IS NOT NULL THEN 1 ELSE 0 END,
		       COALESCE(r.refresh_interval_mins, 0),
		       COALESCE(r.generated_at, 0)
		FROM playlists p
		LEFT JOIN users u ON u.id = p.user_id
		LEFT JOIN recommendation_playlists r ON r.playlist_id = p.id
		WHERE p.id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Comment, &p.Owner, &p.IsDynamic, &p.CreatedAt, &p.UpdatedAt,
			&generated, &p.RefreshIntervalMins, &p.GeneratedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	p.Generated = generated != 0

	tracks, err := d.queryTracks(ctx, trackSelect+`
		JOIN playlist_items i ON i.track_id = t.id
		WHERE i.playlist_id = ?
		ORDER BY i.position`, id)
	if err != nil {
		return nil, nil, err
	}
	p.SongCount = len(tracks)
	for _, t := range tracks {
		p.DurationMS += t.DurationMS
	}
	return &p, tracks, nil
}

// CreatePlaylist inserts a playlist and its initial items.
func (d *DB) CreatePlaylist(ctx context.Context, id, userID, name, comment string, trackIDs []string) error {
	now := time.Now().Unix()
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO playlists (id, user_id, name, comment, created_at, updated_at)
			VALUES (?, NULLIF(?, ''), ?, ?, ?, ?)`,
			id, userID, name, comment, now, now); err != nil {
			return err
		}
		return replacePlaylistItems(ctx, tx, id, trackIDs)
	})
}

// UpdatePlaylist applies a rename/comment and an add/remove item patch.
func (d *DB) UpdatePlaylist(ctx context.Context, id, name, comment string, addIDs []string, removeIndices []int) error {
	now := time.Now().Unix()
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if name != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE playlists SET name = ? WHERE id = ?`, name, id); err != nil {
				return err
			}
		}
		if comment != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE playlists SET comment = ? WHERE id = ?`, comment, id); err != nil {
				return err
			}
		}

		if len(removeIndices) > 0 || len(addIDs) > 0 {
			current, err := playlistTrackIDs(ctx, tx, id)
			if err != nil {
				return err
			}
			current = removeAt(current, removeIndices)
			current = append(current, addIDs...)
			if err := replacePlaylistItems(ctx, tx, id, current); err != nil {
				return err
			}
		}

		_, err := tx.ExecContext(ctx, `UPDATE playlists SET updated_at = ? WHERE id = ?`, now, id)
		return err
	})
}

// DeletePlaylist removes a playlist (items cascade).
func (d *DB) DeletePlaylist(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM playlists WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func playlistTrackIDs(ctx context.Context, tx *sql.Tx, playlistID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT track_id FROM playlist_items WHERE playlist_id = ? ORDER BY position`, playlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func replacePlaylistItems(ctx context.Context, tx *sql.Tx, playlistID string, trackIDs []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_items WHERE playlist_id = ?`, playlistID); err != nil {
		return err
	}
	for i, id := range trackIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO playlist_items (playlist_id, position, track_id) VALUES (?, ?, ?)`,
			playlistID, i, id); err != nil {
			return err
		}
	}
	return nil
}

func removeAt(ids []string, indices []int) []string {
	drop := make(map[int]bool, len(indices))
	for _, i := range indices {
		drop[i] = true
	}
	out := ids[:0]
	for i, id := range ids {
		if !drop[i] {
			out = append(out, id)
		}
	}
	return out
}

// FirstTrackPathByAlbum returns a track path suitable for artwork extraction.
func (d *DB) FirstTrackPathByAlbum(ctx context.Context, albumID string) (string, error) {
	var path string
	err := d.QueryRowContext(ctx, `
		SELECT file_path FROM tracks WHERE album_id = ? ORDER BY disc_number, track_number LIMIT 1`,
		albumID).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return path, err
}

// FirstAlbumIDByArtist returns an album id to use as an artist's cover.
func (d *DB) FirstAlbumIDByArtist(ctx context.Context, artistID string) (string, error) {
	var id string
	err := d.QueryRowContext(ctx, `
		SELECT id FROM albums WHERE artist_id = ? ORDER BY COALESCE(year, 0) DESC LIMIT 1`,
		artistID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// TopSongsByArtist returns an artist's most played songs.
func (d *DB) TopSongsByArtist(ctx context.Context, artistName string, count int) ([]Track, error) {
	if count <= 0 || count > 500 {
		count = 50
	}
	return d.queryTracks(ctx, trackSelect+`
		WHERE ar.name = ? COLLATE NOCASE
		ORDER BY t.play_count DESC, t.title COLLATE NOCASE LIMIT ?`, artistName, count)
}

// TracksByGenre pages through a genre.
func (d *DB) TracksByGenre(ctx context.Context, genre string, count, offset int) ([]Track, error) {
	if count <= 0 || count > 500 {
		count = 50
	}
	if offset < 0 {
		offset = 0
	}
	return d.queryTracks(ctx, trackSelect+`
		WHERE t.genre = ? COLLATE NOCASE
		ORDER BY t.title COLLATE NOCASE LIMIT ? OFFSET ?`, genre, count, offset)
}

// UpsertDynamicPlaylist inserts or rewrites a playlist by explicit id. Used by
// both published mixes and generated recommendations.
func (d *DB) UpsertDynamicPlaylist(ctx context.Context, id, userID, name, comment string, trackIDs []string) error {
	now := time.Now().Unix()
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO playlists (id, user_id, name, comment, is_dynamic, created_at, updated_at)
			VALUES (?, NULLIF(?, ''), ?, ?, 1, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name, comment = excluded.comment, updated_at = excluded.updated_at`,
			id, userID, name, comment, now, now); err != nil {
			return err
		}
		return replacePlaylistItems(ctx, tx, id, trackIDs)
	})
}
