package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

// HistoryEvent is one imported play: a bare scrobble with its real start time.
type HistoryEvent struct {
	TrackID   string
	StartedAt int64
}

// HistoryEventID is the deterministic id for an imported play.
//
// It is derived from the user, track and timestamp, so importing the same
// export twice (or two overlapping exports) cannot create duplicate listens.
// The "h" kind letter and the 32 hex digits keep it in the same id space as
// every other object (no hyphens, no leading digit).
func HistoryEventID(userID, trackID string, startedAt int64) string {
	sum := uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf(
		"soncore:history:%s:%s:%d", userID, trackID, startedAt)))
	return "h" + hex.EncodeToString(sum[:])
}

// ClearImportedHistory removes the plays a previous import added for one user
// and reports how many rows went away. Plays the server recorded itself are
// left alone: they are identified by the "h" id prefix the importer assigns.
func (d *DB) ClearImportedHistory(ctx context.Context, userID string) (int64, error) {
	res, err := d.ExecContext(ctx,
		`DELETE FROM playback_events WHERE user_id = ? AND length(id) = 33 AND id LIKE 'h%'`,
		userID)
	if err != nil {
		return 0, fmt.Errorf("clear imported history: %w", err)
	}
	return res.RowsAffected()
}

// ImportPlaybackEvents records historical plays for one user.
//
// The rows are bare scrobbles: played_ms stays 0, because an export proves a
// track was played, not how much of it. That is the same shape clients produce
// when they only report a scrobble, and TrackTaste already treats it as a
// completed play. session_id stays empty, so the co-listening graph groups the
// history by timestamp gaps instead of inventing sessions.
//
// Two rules keep a re-import idempotent:
//
//   - the id is a hash of (user, track, started_at), and
//   - a play within samePlayWindow seconds of an existing play of the same
//     track is the same listen. Soncore's own plays are already in the export
//     (it scrobbles to Last.fm), and they must not be counted twice.
//
// The global tracks.play_count / last_played_at counters are deliberately not
// touched: they are not per-user, and this is one listener's history. Taste and
// recommendations read playback_events, which is the surface that matters.
func (d *DB) ImportPlaybackEvents(ctx context.Context, userID string, events []HistoryEvent, samePlayWindow int64) (inserted, existing int, err error) {
	if samePlayWindow <= 0 {
		samePlayWindow = 60
	}
	err = d.InTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted, last_report_at)
			SELECT ?, ?, ?, ?,
			       0, COALESCE((SELECT duration_ms FROM tracks WHERE id = ?), 0),
			       0, 0, '', 1, ?
			WHERE NOT EXISTS (
				SELECT 1 FROM playback_events
				WHERE user_id = ? AND track_id = ?
				  AND started_at BETWEEN ? AND ?)
			ON CONFLICT(id) DO NOTHING`)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, e := range events {
			res, err := stmt.ExecContext(ctx,
				HistoryEventID(userID, e.TrackID, e.StartedAt), userID, e.TrackID, e.StartedAt,
				e.TrackID, e.StartedAt,
				userID, e.TrackID, e.StartedAt-samePlayWindow, e.StartedAt+samePlayWindow)
			if err != nil {
				return fmt.Errorf("insert history event for %s at %d: %w", e.TrackID, e.StartedAt, err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n > 0 {
				inserted++
			} else {
				existing++
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, fmt.Errorf("import playback events: %w", err)
	}
	return inserted, existing, nil
}

// LibraryTracks returns every track with its display names, for matching an
// external listening export against the catalogue.
func (d *DB) LibraryTracks(ctx context.Context) ([]Track, error) {
	return d.queryTracks(ctx, trackSelect+`
		ORDER BY t.id`)
}
