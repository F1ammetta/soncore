package db

import (
	"context"
	"database/sql"
	"errors"
)

// StoredLyrics is the raw track_lyrics row. Parsing of structured_json is the
// lyrics package's job; the DB layer keeps the bytes opaque.
type StoredLyrics struct {
	TrackID        string
	Source         string
	Language       string
	Synced         bool
	StructuredJSON string
	PlainText      string
	FetchedAt      int64
	// NegativeUntil is non-zero while a "not found" result is cached.
	NegativeUntil int64
}

// GetStoredLyrics returns the lyrics row for a track, or ErrNotFound.
func (d *DB) GetStoredLyrics(ctx context.Context, trackID string) (*StoredLyrics, error) {
	var (
		l          StoredLyrics
		structured sql.NullString
		plain      sql.NullString
		fetchedAt  sql.NullInt64
		negative   sql.NullInt64
	)
	err := d.QueryRowContext(ctx, `
		SELECT source, language, is_synced, structured_json, plain_text, fetched_at, negative_until
		FROM track_lyrics WHERE track_id = ?`, trackID).
		Scan(&l.Source, &l.Language, &l.Synced, &structured, &plain, &fetchedAt, &negative)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l.TrackID = trackID
	l.StructuredJSON = nullString(structured)
	l.PlainText = nullString(plain)
	if fetchedAt.Valid {
		l.FetchedAt = fetchedAt.Int64
	}
	if negative.Valid {
		l.NegativeUntil = negative.Int64
	}
	return &l, nil
}

// UpsertStoredLyrics writes or replaces a lyrics row.
func (d *DB) UpsertStoredLyrics(ctx context.Context, l StoredLyrics) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO track_lyrics (
			track_id, source, language, is_synced, structured_json, plain_text,
			fetched_at, negative_until
		) VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, NULLIF(?, 0))
		ON CONFLICT(track_id) DO UPDATE SET
			source = excluded.source,
			language = excluded.language,
			is_synced = excluded.is_synced,
			structured_json = excluded.structured_json,
			plain_text = excluded.plain_text,
			fetched_at = excluded.fetched_at,
			negative_until = excluded.negative_until`,
		l.TrackID, l.Source, l.Language, boolInt(l.Synced),
		l.StructuredJSON, l.PlainText, l.FetchedAt, l.NegativeUntil,
	)
	return err
}

// DeleteStoredLyrics removes the row, forcing the next lookup to refetch.
func (d *DB) DeleteStoredLyrics(ctx context.Context, trackID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM track_lyrics WHERE track_id = ?`, trackID)
	return err
}
