package db

import (
	"context"
	"strings"
)

// TrackBrowse is the filter set behind the library page: one query for the
// visible page and one for the total, so the UI can page and sort without
// pulling the whole library into the browser.
type TrackBrowse struct {
	Query    string
	Genre    string
	ArtistID string
	AlbumID  string
	Starred  bool
	// UserID scopes the starred filter; stars are per user.
	UserID string
	// Sort is one of title (default), artist, album, newest, plays.
	Sort   string
	Limit  int
	Offset int
}

// trackSortSQL maps the public sort names onto columns. Anything unknown falls
// back to title, so a client can never inject SQL through the sort parameter.
func trackSortSQL(sort string) string {
	switch sort {
	case "artist":
		return "COALESCE(ar.name, '') COLLATE NOCASE, COALESCE(al.name, '') COLLATE NOCASE, t.disc_number, t.track_number, t.id"
	case "album":
		return "COALESCE(al.name, '') COLLATE NOCASE, t.disc_number, t.track_number, t.id"
	case "newest":
		return "t.created_at DESC, t.id"
	case "plays":
		return "t.play_count DESC, t.sort_title COLLATE NOCASE, t.id"
	case "duration":
		return "t.duration_ms DESC, t.id"
	default:
		return "t.sort_title COLLATE NOCASE, t.id"
	}
}

// BrowseTracks returns one page of tracks plus the total that matches the
// filter, for pagination and for the "x of y" footer.
func (d *DB) BrowseTracks(ctx context.Context, f TrackBrowse) ([]Track, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	where := []string{"1 = 1"}
	args := make([]any, 0, 6)
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where,
			`(t.title LIKE ? COLLATE NOCASE OR COALESCE(ar.name, '') LIKE ? COLLATE NOCASE
			  OR COALESCE(al.name, '') LIKE ? COLLATE NOCASE)`)
		args = append(args, like, like, like)
	}
	if f.Genre != "" {
		where = append(where, "t.genre = ? COLLATE NOCASE")
		args = append(args, f.Genre)
	}
	if f.ArtistID != "" {
		where = append(where, "t.artist_id = ?")
		args = append(args, f.ArtistID)
	}
	if f.AlbumID != "" {
		where = append(where, "t.album_id = ?")
		args = append(args, f.AlbumID)
	}
	if f.Starred {
		where = append(where, `EXISTS (
			SELECT 1 FROM user_annotations ua
			WHERE ua.user_id = ? AND ua.kind = 'track' AND ua.item_id = t.id
			  AND ua.starred_at IS NOT NULL)`)
		args = append(args, f.UserID)
	}

	from := `FROM tracks t
		LEFT JOIN albums al ON al.id = t.album_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE ` + strings.Join(where, " AND ")

	var total int
	if err := d.QueryRowContext(ctx, `SELECT COUNT(1) `+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	tracks, err := d.queryTracks(ctx, trackSelect+`
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY `+trackSortSQL(f.Sort)+`
		LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	return tracks, total, nil
}
