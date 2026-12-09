package db

import (
	"context"
	"math"
	"time"
)

// TracksWithFeatures returns every analysed track plus its features, in one
// pass. Used by the mix engine, which needs the whole candidate pool.
func (d *DB) TracksWithFeatures(ctx context.Context) ([]Track, map[string]AudioFeatures, error) {
	tracks, err := d.queryTracks(ctx, trackSelect+`
		WHERE EXISTS (SELECT 1 FROM track_audio_features f WHERE f.track_id = t.id)
		ORDER BY t.id`)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	features, err := d.FeaturesByTrackIDs(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	return tracks, features, nil
}

// LibraryStats is the aggregate view the telemetry page needs.
type LibraryStats struct {
	Tracks    int `json:"tracks"`
	Albums    int `json:"albums"`
	Artists   int `json:"artists"`
	Genres    int `json:"genres"`
	Analysed  int `json:"analysed"`
	Embedded  int `json:"embedded"`
	Playlists int `json:"playlists"`
}

// Stats computes library-wide counters.
func (d *DB) Stats(ctx context.Context) (LibraryStats, error) {
	var s LibraryStats
	queries := []struct {
		dst *int
		sql string
	}{
		{&s.Tracks, `SELECT count(*) FROM tracks`},
		{&s.Albums, `SELECT count(*) FROM albums`},
		{&s.Artists, `SELECT count(*) FROM artists`},
		{&s.Genres, `SELECT count(DISTINCT genre) FROM tracks WHERE genre <> ''`},
		{&s.Analysed, `SELECT count(*) FROM track_audio_features WHERE analyzer = 'soncore-dsp'`},
		{&s.Embedded, `SELECT count(*) FROM track_vectors_embed`},
		{&s.Playlists, `SELECT count(*) FROM playlists`},
	}
	for _, q := range queries {
		if err := d.QueryRowContext(ctx, q.sql).Scan(q.dst); err != nil {
			return s, err
		}
	}
	return s, nil
}

// TrackPlayStat is one row of the completion leaderboard.
type TrackPlayStat struct {
	TrackID        string  `json:"trackId"`
	Title          string  `json:"title"`
	Artist         string  `json:"artist"`
	Plays          int     `json:"plays"`
	AvgCompletion  float64 `json:"avgCompletion"`
	SkipRate       float64 `json:"skipRate"`
	AvgPlayedMS    int64   `json:"avgPlayedMs"`
	TrackDurationM int64   `json:"trackDurationMs"`
}

// TopCompleted ranks the listener's tracks by average completion ratio (not raw
// play count). It is per user: the rows name what this account played, so they
// must not be aggregated across the household.
func (d *DB) TopCompleted(ctx context.Context, userID string, limit int) ([]TrackPlayStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := d.QueryContext(ctx, `
		SELECT t.id, t.title, COALESCE(ar.name, ''),
		       COUNT(e.id) AS plays,
		       COALESCE(AVG(CASE WHEN e.played_ms > 0 THEN e.completion_ratio END), 0) AS avg_completion,
		       AVG(e.was_skipped) AS skip_rate,
		       AVG(e.played_ms) AS avg_played,
		       t.duration_ms
		FROM playback_events e
		JOIN tracks t ON t.id = e.track_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE e.user_id = ?
		GROUP BY t.id
		ORDER BY avg_completion DESC, plays DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TrackPlayStat
	for rows.Next() {
		var (
			s         TrackPlayStat
			avgPlayed float64
		)
		if err := rows.Scan(&s.TrackID, &s.Title, &s.Artist, &s.Plays,
			&s.AvgCompletion, &s.SkipRate, &avgPlayed, &s.TrackDurationM); err != nil {
			return nil, err
		}
		// SQLite's AVG is a float. Scanning it into an int64 only worked while
		// every average happened to be whole; it round-trips through the text
		// form, so 52710.5 failed with "invalid syntax". Round here instead.
		s.AvgPlayedMS = int64(math.Round(avgPlayed))
		out = append(out, s)
	}
	return out, rows.Err()
}

// PlaybackSummary is the library-wide listening picture.
type PlaybackSummary struct {
	Events int `json:"events"`
	// Positioned counts plays that reported a position. Without those, skip
	// detection and completion-based recommendations have no signal.
	Positioned    int     `json:"positioned"`
	SkipRate      float64 `json:"skipRate"`
	AvgCompletion float64 `json:"avgCompletion"`
}

// PlaybackStats aggregates one listener's recorded playback events.
func (d *DB) PlaybackStats(ctx context.Context, userID string) (PlaybackSummary, error) {
	var s PlaybackSummary
	err := d.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN played_ms > 0 THEN 1 ELSE 0 END), 0),
		       COALESCE(AVG(was_skipped), 0),
		       COALESCE(AVG(CASE WHEN played_ms > 0 THEN completion_ratio END), 0)
		FROM playback_events
		WHERE user_id = ?`, userID).Scan(&s.Events, &s.Positioned, &s.SkipRate, &s.AvgCompletion)
	return s, err
}

// PlaybackEvent is one row of listening history, joined with track identity.
type PlaybackEvent struct {
	TrackID    string  `json:"trackId"`
	AlbumID    string  `json:"albumId,omitempty"`
	ArtistID   string  `json:"artistId,omitempty"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Album      string  `json:"album,omitempty"`
	StartedAt  int64   `json:"startedAt"`
	PlayedMS   int64   `json:"playedMs"`
	DurationMS int64   `json:"durationMs"`
	Completion float64 `json:"completion"`
	Skipped    bool    `json:"skipped"`
}

// RecentPlayback returns the user's latest plays, newest first.
func (d *DB) RecentPlayback(ctx context.Context, userID string, limit int) ([]PlaybackEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.QueryContext(ctx, `
		SELECT e.track_id, COALESCE(t.album_id, ''), COALESCE(t.artist_id, ''),
		       t.title, COALESCE(ar.name, ''), COALESCE(al.name, ''),
		       e.started_at, e.played_ms, e.track_duration_ms, e.completion_ratio, e.was_skipped
		FROM playback_events e
		JOIN tracks t ON t.id = e.track_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		LEFT JOIN albums al ON al.id = t.album_id
		WHERE e.user_id = ?
		ORDER BY e.started_at DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PlaybackEvent
	for rows.Next() {
		var (
			e         PlaybackEvent
			skipped   int
			startedAt int64
		)
		if err := rows.Scan(&e.TrackID, &e.AlbumID, &e.ArtistID, &e.Title, &e.Artist, &e.Album,
			&startedAt, &e.PlayedMS, &e.DurationMS, &e.Completion, &skipped); err != nil {
			return nil, err
		}
		e.StartedAt = startedAt
		e.Skipped = skipped != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// TrackTaste is one track's aggregate listening behaviour.
type TrackTaste struct {
	Plays int
	// AvgCompletion is only over plays that carried a position.
	AvgCompletion float64
	// HasCompletion is false when every play was a bare scrobble, in which case
	// the completion figure is unknown rather than zero.
	HasCompletion bool
	Skips         int
	LastPlayedAt  int64
	// Plays30d is how often the track was started in the last 30 days. It is
	// the evidence "On Repeat" uses.
	Plays30d int
	// RecentSkips counts skips in the last 14 days; several mean "stop
	// recommending this for a while".
	RecentSkips int
	// Rating is the user's star rating (0 = unrated). Starred is a track-level
	// favourite set through `star`.
	Rating  int
	Starred bool
}

// PlayEventLite is the minimum needed to reconstruct listening sessions.
type PlayEventLite struct {
	TrackID   string
	StartedAt int64
	SessionID string
}

// RecentPlayEvents returns a user's plays since a timestamp, oldest first.
func (d *DB) RecentPlayEvents(ctx context.Context, userID string, since int64, limit int) ([]PlayEventLite, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT track_id, started_at, COALESCE(session_id, '')
		FROM playback_events
		WHERE user_id = ? AND started_at > ?
		ORDER BY started_at ASC
		LIMIT ?`, userID, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PlayEventLite
	for rows.Next() {
		var e PlayEventLite
		if err := rows.Scan(&e.TrackID, &e.StartedAt, &e.SessionID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListeningSince reports how many plays (and distinct tracks) landed after a
// timestamp. Recommendation refresh uses it to regenerate when the listener has
// actually listened, instead of waiting a whole day for the interval.
func (d *DB) ListeningSince(ctx context.Context, userID string, since int64) (plays, tracks int, err error) {
	err = d.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT track_id)
		FROM playback_events
		WHERE user_id = ? AND started_at > ?`, userID, since).Scan(&plays, &tracks)
	return plays, tracks, err
}

// TrackTaste aggregates playback_events per track for a user. Plays without a
// position (bare scrobbles) contribute to the count but not to completion.
func (d *DB) TrackTaste(ctx context.Context, userID string) (map[string]TrackTaste, error) {
	now := time.Now().Unix()
	rows, err := d.QueryContext(ctx, `
		SELECT e.track_id,
		       COUNT(*) FILTER (WHERE e.counted = 1 OR e.played_ms > 0),
		       COALESCE(AVG(CASE WHEN e.played_ms > 0 THEN e.completion_ratio END), 0),
		       COALESCE(SUM(CASE WHEN e.played_ms > 0 THEN 1 ELSE 0 END), 0),
		       SUM(e.was_skipped),
		       MAX(e.started_at),
		       COUNT(*) FILTER (WHERE e.started_at > ? AND (e.counted = 1 OR e.played_ms > 0)),
		       COALESCE(SUM(CASE WHEN e.was_skipped = 1 AND e.started_at > ? THEN 1 ELSE 0 END), 0),
		       COALESCE(ua.rating, 0),
		       CASE WHEN ua.starred_at IS NOT NULL THEN 1 ELSE 0 END
		FROM playback_events e
		LEFT JOIN user_annotations ua
		       ON ua.user_id = e.user_id AND ua.kind = 'track' AND ua.item_id = e.track_id
		WHERE e.user_id = ?
		GROUP BY e.track_id`, now-30*24*3600, now-14*24*3600, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]TrackTaste)
	for rows.Next() {
		var (
			id         string
			t          TrackTaste
			positioned int
			starred    int
		)
		if err := rows.Scan(&id, &t.Plays, &t.AvgCompletion, &positioned, &t.Skips,
			&t.LastPlayedAt, &t.Plays30d, &t.RecentSkips, &t.Rating, &starred); err != nil {
			return nil, err
		}
		t.HasCompletion = positioned > 0
		t.Starred = starred != 0
		out[id] = t
	}
	return out, rows.Err()
}
