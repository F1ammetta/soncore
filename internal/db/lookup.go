package db

import (
	"context"
	"database/sql"
	"errors"
)

// FindTrackByTitleArtist resolves a song for the legacy getLyrics endpoint.
func (d *DB) FindTrackByTitleArtist(ctx context.Context, title, artist string) (*Track, error) {
	q := trackSelect + ` WHERE t.title = ? COLLATE NOCASE`
	args := []any{title}
	if artist != "" {
		q += ` AND ar.name = ? COLLATE NOCASE`
		args = append(args, artist)
	}
	q += ` ORDER BY t.play_count DESC LIMIT 1`

	t, err := scanTrack(d.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// AllTrackFiles returns every indexed (id, path) pair for prune passes.
func (d *DB) AllTrackFiles(ctx context.Context) ([]struct {
	ID   string
	Path string
}, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, file_path FROM tracks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []struct {
		ID   string
		Path string
	}
	for rows.Next() {
		var v struct {
			ID   string
			Path string
		}
		if err := rows.Scan(&v.ID, &v.Path); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
