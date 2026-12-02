package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
)

// RememberPlaylistID records the id assigned to a generated playlist key.
//
// The mapping outlives the playlist itself: a key that is not generated for a
// refresh may return later, and it must reuse the same id so clients update the
// playlist they already imported instead of adding another copy.
func (d *DB) RememberPlaylistID(ctx context.Context, userID, kind, key, playlistID string) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO recommendation_playlist_ids (user_id, kind, key, playlist_id, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, kind, key) DO UPDATE SET playlist_id = excluded.playlist_id`,
		userID, kind, key, playlistID, time.Now().Unix())
	return err
}

// PlaylistIDFor returns the id previously assigned to a generated playlist key.
func (d *DB) PlaylistIDFor(ctx context.Context, userID, kind, key string) (string, bool, error) {
	var id string
	err := d.QueryRowContext(ctx, `
		SELECT playlist_id FROM recommendation_playlist_ids
		WHERE user_id = ? AND kind = ? AND key = ?`, userID, kind, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// DeterministicPlaylistID is the id used for a key that has never had one.
// UUIDv5 from the same namespace as library objects keeps it reproducible; the
// "p" prefix and the missing hyphens keep it usable as a D-Bus path element
// (see db.NewID).
func DeterministicPlaylistID(userID, kind, key string) string {
	sum := uuid.NewSHA1(uuid.NameSpaceURL, []byte("soncore:recommendation:"+userID+":"+kind+":"+key))
	return "p" + hex.EncodeToString(sum[:])
}
