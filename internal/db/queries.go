package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const trackSelect = `
SELECT t.id, COALESCE(t.album_id, ''), COALESCE(al.name, ''),
       COALESCE(t.artist_id, ''), COALESCE(ar.name, ''),
       COALESCE(t.album_artist_id, t.artist_id, ''), COALESCE(aa.name, ar.name, ''),
       t.title, t.sort_title, t.track_number, t.disc_number, COALESCE(t.year, 0),
       t.genre, t.duration_ms, t.bitrate, t.sample_rate, t.channels, t.bit_depth,
       t.format, t.file_path, t.file_mtime, t.file_size, t.replaygain_track_db,
       t.play_count, t.skip_count, t.last_played_at, t.rating, t.starred_at,
       t.created_at, t.updated_at
FROM tracks t
LEFT JOIN albums al ON al.id = t.album_id
LEFT JOIN artists ar ON ar.id = t.artist_id
LEFT JOIN artists aa ON aa.id = t.album_artist_id`

func scanTrack(row interface{ Scan(...any) error }) (*Track, error) {
	var (
		t                         Track
		year, lastPlayed, starred sql.NullInt64
		replaygain                sql.NullFloat64
	)
	err := row.Scan(
		&t.ID, &t.AlbumID, &t.AlbumName, &t.ArtistID, &t.ArtistName,
		&t.AlbumArtistID, &t.AlbumArtistName,
		&t.Title, &t.SortTitle, &t.TrackNumber, &t.DiscNumber, &year,
		&t.Genre, &t.DurationMS, &t.Bitrate, &t.SampleRate, &t.Channels, &t.BitDepth,
		&t.Format, &t.FilePath, &t.FileMTime, &t.FileSize, &replaygain,
		&t.PlayCount, &t.SkipCount, &lastPlayed, &t.Rating, &starred,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Year = int(year.Int64)
	t.LastPlayedAt = scanInt64Ptr(lastPlayed)
	t.StarredAt = scanInt64Ptr(starred)
	t.ReplayGainDB = scanFloatPtr(replaygain)
	return &t, nil
}

// ---------------------------------------------------------------- users ----

// CountUsers returns the number of rows in users (bootstrap check).
func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts a user. At least one of passwordEnc / passwordHash should
// be set; both are optional to allow API-key-only accounts later.
func (d *DB) CreateUser(ctx context.Context, u User) error {
	now := time.Now().Unix()
	_, err := d.ExecContext(ctx, `
		INSERT INTO users (id, username, password_enc, password_hash, is_admin, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, nullableBytes(u.PasswordEnc), nullableStringVal(u.PasswordHash),
		boolInt(u.IsAdmin), boolInt(u.Enabled), now, now)
	return err
}

// UpdateUserPasswords rewrites both credential forms (used by admin tooling).
func (d *DB) UpdateUserPasswords(ctx context.Context, id string, enc []byte, hash string) error {
	_, err := d.ExecContext(ctx, `
		UPDATE users SET password_enc = ?, password_hash = ?, session_version = session_version + 1, updated_at = ? WHERE id = ?`,
		nullableBytes(enc), nullableStringVal(hash), time.Now().Unix(), id)
	return err
}

// checkAffected maps "no rows changed" to ErrNotFound for single-row writes.
func checkAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListUsers returns every account without credential material, by name.
func (d *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, username, is_admin, enabled, created_at
		FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.IsAdmin, &u.Enabled, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// GetUserByID loads one account (used by admin tooling).
func (d *DB) GetUserByID(ctx context.Context, id string) (*User, error) {
	return d.scanUser(d.QueryRowContext(ctx, `
		SELECT id, username, password_enc, COALESCE(password_hash, ''), is_admin, enabled, session_version, created_at
		FROM users WHERE id = ?`, id))
}

// SetUserFlags enables/disables an account and sets its admin bit.
func (d *DB) SetUserFlags(ctx context.Context, id string, enabled, admin bool) error {
	// Disabling must revoke outstanding sessions; a demotion is picked up from
	// the DB by requireSession, so the user can stay signed in as a normal
	// account (and does not lose their place).
	q := `UPDATE users SET enabled = ?, is_admin = ?, updated_at = ? WHERE id = ?`
	if !enabled {
		q = `UPDATE users SET enabled = ?, is_admin = ?, session_version = session_version + 1,
			updated_at = ? WHERE id = ?`
	}
	res, err := d.ExecContext(ctx, q, boolInt(enabled), boolInt(admin), time.Now().Unix(), id)
	if err != nil {
		return err
	}
	return checkAffected(res)
}

// DeleteUser removes an account. Owned rows (playlists, events, keys) cascade.
func (d *DB) DeleteUser(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res)
}

// CountEnabledAdmins reports how many accounts could still administer the
// server. It guards the last-admin invariants.
func (d *DB) CountEnabledAdmins(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM users WHERE is_admin = 1 AND enabled = 1`).Scan(&n)
	return n, err
}

// FindUserByUsername looks a user up case-insensitively.
func (d *DB) FindUserByUsername(ctx context.Context, username string) (*User, error) {
	return d.scanUser(d.QueryRowContext(ctx, `
		SELECT id, username, password_enc, COALESCE(password_hash, ''), is_admin, enabled, session_version, created_at
		FROM users WHERE username = ? COLLATE NOCASE`, username))
}

// FindUserByAPIKeyHash resolves an API key digest to its owner.
func (d *DB) FindUserByAPIKeyHash(ctx context.Context, hash string) (*User, error) {
	return d.scanUser(d.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.password_enc, COALESCE(u.password_hash, ''), u.is_admin, u.enabled, u.session_version, u.created_at
		FROM users u
		JOIN api_keys k ON k.user_id = u.id
		WHERE k.key_hash = ? AND k.revoked_at IS NULL`, hash))
}

func (d *DB) scanUser(row *sql.Row) (*User, error) {
	var (
		u   User
		enc []byte
	)
	err := row.Scan(&u.ID, &u.Username, &enc, &u.PasswordHash, &u.IsAdmin, &u.Enabled, &u.SessionVersion, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.PasswordEnc = enc
	return &u, nil
}

// TouchAPIKey records last use, at most once every five minutes. A read-only
// stream authenticated by an API key must not take SQLite's immediate write
// lock on every range request.
func (d *DB) TouchAPIKey(ctx context.Context, hash string) error {
	now := time.Now().Unix()
	var last sql.NullInt64
	err := d.QueryRowContext(ctx, `SELECT last_used_at FROM api_keys WHERE key_hash = ?`, hash).Scan(&last)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if last.Valid && now-last.Int64 < 300 {
		return nil
	}
	_, err = d.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE key_hash = ?`, now, hash)
	return err
}

// CreateAPIKey stores a hashed key.
func (d *DB) CreateAPIKey(ctx context.Context, id, userID, name, hash, prefix, scopes string) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO api_keys (id, user_id, name, key_hash, key_prefix, scopes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, userID, name, hash, prefix, scopes, time.Now().Unix())
	return err
}

// RevokeAPIKey soft-deletes a key.
func (d *DB) RevokeAPIKey(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE id = ?`, time.Now().Unix(), id)
	return err
}

// ------------------------------------------------------------ folders ----

// EnsureMusicFolder records the configured library root.
func (d *DB) EnsureMusicFolder(ctx context.Context, name, path string) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO music_folders (id, name, path) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, path = excluded.path`, name, path)
	return err
}

// ListMusicFolders returns every configured root.
func (d *DB) ListMusicFolders(ctx context.Context) ([]struct {
	ID         int
	Name, Path string
}, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, name, path FROM music_folders ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []struct {
		ID         int
		Name, Path string
	}
	for rows.Next() {
		var f struct {
			ID         int
			Name, Path string
		}
		if err := rows.Scan(&f.ID, &f.Name, &f.Path); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// --------------------------------------------------------------- scan ----

// ExistingTrack returns the id, mtime, and size for a path, or ErrNotFound.
func (d *DB) ExistingTrack(ctx context.Context, path string) (id string, mtime, size int64, err error) {
	err = d.QueryRowContext(ctx,
		`SELECT id, file_mtime, file_size FROM tracks WHERE file_path = ?`, path).
		Scan(&id, &mtime, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, ErrNotFound
	}
	return id, mtime, size, err
}

// UpsertArtist writes an artist row keyed by deterministic id.
func (d *DB) UpsertArtist(ctx context.Context, id, name, sortName string) error {
	now := time.Now().Unix()
	_, err := d.ExecContext(ctx, `
		INSERT INTO artists (id, name, sort_name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, sort_name = excluded.sort_name,
			updated_at = excluded.updated_at`,
		id, name, sortName, now, now)
	return err
}

// UpsertAlbum writes an album row and returns nothing; caller supplies ids.
func (d *DB) UpsertAlbum(ctx context.Context, id, artistID, name, sortName string, year int, genre, coverArt string) error {
	now := time.Now().Unix()
	_, err := d.ExecContext(ctx, `
		INSERT INTO albums (id, artist_id, name, sort_name, year, genre, cover_art, created_at, updated_at)
		VALUES (?, NULLIF(?, ''), ?, ?, NULLIF(?, 0), ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			artist_id = excluded.artist_id, name = excluded.name, sort_name = excluded.sort_name,
			year = COALESCE(excluded.year, albums.year), genre = COALESCE(excluded.genre, albums.genre),
			cover_art = COALESCE(excluded.cover_art, albums.cover_art), updated_at = excluded.updated_at`,
		id, artistID, name, sortName, year, genre, coverArt, now, now)
	return err
}

// UpsertTrack inserts or refreshes a track row.
func (d *DB) UpsertTrack(ctx context.Context, t Track) error {
	now := time.Now().Unix()
	_, err := d.ExecContext(ctx, `
		INSERT INTO tracks (
			id, album_id, artist_id, album_artist_id, title, sort_title, track_number, disc_number, year, genre,
			duration_ms, bitrate, sample_rate, channels, bit_depth, format, file_path,
			file_mtime, file_size, replaygain_track_db, created_at, updated_at
		) VALUES (?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			album_id = excluded.album_id, artist_id = excluded.artist_id,
			album_artist_id = excluded.album_artist_id,
			title = excluded.title, sort_title = excluded.sort_title,
			track_number = excluded.track_number, disc_number = excluded.disc_number,
			year = excluded.year, genre = excluded.genre,
			duration_ms = excluded.duration_ms, bitrate = excluded.bitrate,
			sample_rate = excluded.sample_rate, channels = excluded.channels,
			bit_depth = excluded.bit_depth, format = excluded.format,
			file_path = excluded.file_path, file_mtime = excluded.file_mtime,
			file_size = excluded.file_size, replaygain_track_db = excluded.replaygain_track_db,
			updated_at = excluded.updated_at`,
		t.ID, t.AlbumID, t.ArtistID, t.AlbumArtistID, t.Title, t.SortTitle, t.TrackNumber, t.DiscNumber, t.Year, t.Genre,
		t.DurationMS, t.Bitrate, t.SampleRate, t.Channels, t.BitDepth, t.Format, t.FilePath,
		t.FileMTime, t.FileSize, nullableFloat(t.ReplayGainDB), now, now)
	return err
}

// DeleteTrack removes a track (cascades features/lyrics/embeddings).
func (d *DB) DeleteTrack(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM tracks WHERE id = ?`, id)
	return err
}

// PruneAlbumsAndArtists removes rows no longer referenced by any track.
func (d *DB) PruneAlbumsAndArtists(ctx context.Context) error {
	if _, err := d.ExecContext(ctx,
		`DELETE FROM albums WHERE id NOT IN (SELECT DISTINCT album_id FROM tracks WHERE album_id IS NOT NULL)`); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx,
		`DELETE FROM artists WHERE id NOT IN (SELECT artist_id FROM tracks WHERE artist_id IS NOT NULL)
		                     AND id NOT IN (SELECT artist_id FROM albums WHERE artist_id IS NOT NULL)`)
	return err
}

// ------------------------------------------------------------ browsing ----

// ListArtists returns artists with album counts, optionally only starred.
func (d *DB) ListArtists(ctx context.Context, starredOnly bool) ([]Artist, error) {
	q := `
		SELECT ar.id, ar.name, ar.sort_name, ar.cover_art, ar.starred_at,
		       (SELECT COUNT(*) FROM albums al WHERE al.artist_id = ar.id) AS album_count
		FROM artists ar`
	if starredOnly {
		q += ` WHERE ar.starred_at IS NOT NULL`
	}
	q += ` ORDER BY ar.name COLLATE NOCASE`
	return d.queryArtists(ctx, q)
}

func (d *DB) queryArtists(ctx context.Context, q string, args ...any) ([]Artist, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Artist
	for rows.Next() {
		var (
			a       Artist
			cover   sql.NullString
			starred sql.NullInt64
		)
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &cover, &starred, &a.AlbumCount); err != nil {
			return nil, err
		}
		a.CoverArt = nullString(cover)
		a.StarredAt = scanInt64Ptr(starred)
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetArtist loads a single artist with its album count.
func (d *DB) GetArtist(ctx context.Context, id string) (*Artist, error) {
	list, err := d.queryArtists(ctx, `
		SELECT ar.id, ar.name, ar.sort_name, ar.cover_art, ar.starred_at,
		       (SELECT COUNT(*) FROM albums al WHERE al.artist_id = ar.id)
		FROM artists ar WHERE ar.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// GetArtistByName resolves an artist by display name. Last.fm returns names,
// not ids, so the info endpoints need this to link similar artists locally.
func (d *DB) GetArtistByName(ctx context.Context, name string) (*Artist, error) {
	list, err := d.queryArtists(ctx, `
		SELECT ar.id, ar.name, ar.sort_name, ar.cover_art, ar.starred_at,
		       (SELECT COUNT(*) FROM albums al WHERE al.artist_id = ar.id)
		FROM artists ar WHERE ar.name = ? COLLATE NOCASE
		ORDER BY ar.name LIMIT 1`, name)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

const albumSelect = `
SELECT al.id, COALESCE(al.artist_id, ''), COALESCE(ar.name, ''), al.name, al.sort_name,
       COALESCE(al.year, 0), al.genre, COALESCE(al.cover_art, ''), al.starred_at, al.created_at,
       (SELECT COUNT(*) FROM tracks t WHERE t.album_id = al.id),
       (SELECT COALESCE(SUM(t.duration_ms), 0) FROM tracks t WHERE t.album_id = al.id),
       (SELECT COALESCE(SUM(t.play_count), 0) FROM tracks t WHERE t.album_id = al.id)
FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id`

func scanAlbum(row interface{ Scan(...any) error }) (*Album, error) {
	var (
		a       Album
		starred sql.NullInt64
	)
	if err := row.Scan(&a.ID, &a.ArtistID, &a.ArtistName, &a.Name, &a.SortName,
		&a.Year, &a.Genre, &a.CoverArt, &starred, &a.CreatedAt,
		&a.SongCount, &a.DurationMS, &a.PlayCount); err != nil {
		return nil, err
	}
	a.StarredAt = scanInt64Ptr(starred)
	return &a, nil
}

// GetAlbum loads an album by id.
func (d *DB) GetAlbum(ctx context.Context, id string) (*Album, error) {
	a, err := scanAlbum(d.QueryRowContext(ctx, albumSelect+` WHERE al.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// ListAlbumsByArtist returns an artist's albums, newest year first.
func (d *DB) ListAlbumsByArtist(ctx context.Context, artistID string) ([]Album, error) {
	return d.queryAlbums(ctx, albumSelect+` WHERE al.artist_id = ? ORDER BY COALESCE(al.year, 0) DESC, al.name COLLATE NOCASE`, artistID)
}

func (d *DB) queryAlbums(ctx context.Context, q string, args ...any) ([]Album, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Album
	for rows.Next() {
		a, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// AlbumListType enumerates the Subsonic getAlbumList(2) `type` values.
type AlbumListType string

const (
	AlbumNewest               AlbumListType = "newest"
	AlbumRecent               AlbumListType = "recent"
	AlbumFrequent             AlbumListType = "frequent"
	AlbumHighest              AlbumListType = "highest"
	AlbumByYear               AlbumListType = "byYear"
	AlbumByGenre              AlbumListType = "byGenre"
	AlbumAlphabeticalByName   AlbumListType = "alphabeticalByName"
	AlbumAlphabeticalByArtist AlbumListType = "alphabeticalByArtist"
	AlbumStarred              AlbumListType = "starred"
	AlbumRandom               AlbumListType = "random"
)

// ListAlbums implements getAlbumList / getAlbumList2 ordering modes.
func (d *DB) ListAlbums(ctx context.Context, kind AlbumListType, size, offset, fromYear, toYear int, genre, userID string) ([]Album, error) {
	if size <= 0 || size > 500 {
		size = 50
	}
	if offset < 0 {
		offset = 0
	}

	var (
		q    string
		args []any
	)
	switch kind {
	case AlbumNewest:
		q = albumSelect + ` ORDER BY al.created_at DESC, al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{size, offset}
	case AlbumRecent, AlbumFrequent:
		// "Recent" and "most played" are the listener's own history. The
		// global tracks.last_played_at / play_count columns cannot answer
		// them: one household account's play would put the album on
		// everybody's shelf. Aggregate this user's events once rather than
		// scanning per album.
		order := "p.last_at DESC"
		if kind == AlbumFrequent {
			order = "p.plays DESC, p.last_at DESC"
		}
		q = `WITH per_album AS (
		       SELECT t.album_id AS album_id, MAX(e.started_at) AS last_at, COUNT(*) AS plays
		       FROM playback_events e
		       JOIN tracks t ON t.id = e.track_id
		       WHERE e.user_id = ? AND (e.counted = 1 OR e.played_ms > 0)
		       GROUP BY t.album_id)
		     ` + albumSelect + `
		     JOIN per_album p ON p.album_id = al.id
		     ORDER BY ` + order + `, al.name COLLATE NOCASE
		     LIMIT ? OFFSET ?`
		args = []any{userID, size, offset}
	case AlbumHighest:
		q = `SELECT al.id, COALESCE(al.artist_id,''), COALESCE(ar.name,''), al.name, al.sort_name,
		            COALESCE(al.year,0), al.genre, COALESCE(al.cover_art,''), al.starred_at, al.created_at,
		            (SELECT COUNT(*) FROM tracks t WHERE t.album_id=al.id),
		            (SELECT COALESCE(SUM(t.duration_ms),0) FROM tracks t WHERE t.album_id=al.id),
		            (SELECT COALESCE(SUM(t.play_count),0) FROM tracks t WHERE t.album_id=al.id)
		     FROM albums al LEFT JOIN artists ar ON ar.id=al.artist_id
		     ORDER BY (SELECT COALESCE(AVG(ua.rating),0) FROM tracks t
		               JOIN user_annotations ua ON ua.kind = 'track' AND ua.item_id = t.id
		                    AND ua.user_id = ? AND ua.rating > 0
		               WHERE t.album_id=al.id) DESC,
		              al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{userID, size, offset}
	case AlbumByYear:
		q = albumSelect + ` WHERE COALESCE(al.year, 0) BETWEEN ? AND ?
		     ORDER BY al.year DESC, al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{fromYear, toYear, size, offset}
	case AlbumByGenre:
		q = albumSelect + ` WHERE al.genre = ? COLLATE NOCASE
		     ORDER BY al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{genre, size, offset}
	case AlbumAlphabeticalByName:
		q = albumSelect + ` ORDER BY al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{size, offset}
	case AlbumAlphabeticalByArtist:
		q = albumSelect + ` ORDER BY COALESCE(ar.name,'') COLLATE NOCASE, COALESCE(al.year,0) DESC,
		     al.name COLLATE NOCASE LIMIT ? OFFSET ?`
		args = []any{size, offset}
	case AlbumStarred:
		q = albumSelect + `
			JOIN user_annotations ua ON ua.item_id = al.id AND ua.kind = 'album'
			WHERE ua.user_id = ? AND ua.starred_at IS NOT NULL
			ORDER BY ua.starred_at DESC LIMIT ? OFFSET ?`
		args = []any{userID, size, offset}
	case AlbumRandom:
		q = albumSelect + ` ORDER BY RANDOM() LIMIT ? OFFSET ?`
		args = []any{size, offset}
	default:
		return nil, fmt.Errorf("unsupported album list type %q", kind)
	}
	return d.queryAlbums(ctx, q, args...)
}

// GetTrack loads a track by id.
func (d *DB) GetTrack(ctx context.Context, id string) (*Track, error) {
	t, err := scanTrack(d.QueryRowContext(ctx, trackSelect+` WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// ListTracksByAlbum returns tracks in disc/track order.
func (d *DB) ListTracksByAlbum(ctx context.Context, albumID string) ([]Track, error) {
	return d.queryTracks(ctx, trackSelect+` WHERE t.album_id = ? ORDER BY t.disc_number, t.track_number, t.title`, albumID)
}

func (d *DB) queryTracks(ctx context.Context, q string, args ...any) ([]Track, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Track
	for rows.Next() {
		t, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// RandomTracks returns `size` random songs, optionally filtered by genre and year.
func (d *DB) RandomTracks(ctx context.Context, size int, genre string, fromYear, toYear int) ([]Track, error) {
	if size <= 0 || size > 500 {
		size = 10
	}
	q := trackSelect
	var (
		where []string
		args  []any
	)
	if genre != "" {
		where = append(where, `t.genre = ? COLLATE NOCASE`)
		args = append(args, genre)
	}
	if fromYear > 0 {
		where = append(where, `COALESCE(t.year, 0) >= ?`)
		args = append(args, fromYear)
	}
	if toYear > 0 {
		where = append(where, `COALESCE(t.year, 0) <= ?`)
		args = append(args, toYear)
	}
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY RANDOM() LIMIT ?`
	args = append(args, size)
	return d.queryTracks(ctx, q, args...)
}

// SearchResult bundles search3 output.
type SearchResult struct {
	Artists []Artist
	Albums  []Album
	Tracks  []Track
}

// Search3 implements search2/search3. An empty query means "everything",
// which is how Symfonium performs a full library delta sync.
func (d *DB) Search3(ctx context.Context, query string, artistCount, artistOffset, albumCount, albumOffset, songCount, songOffset int) (*SearchResult, error) {
	like := "%" + query + "%"
	res := &SearchResult{}

	if artistCount > 0 {
		var err error
		res.Artists, err = d.queryArtists(ctx, `
			SELECT ar.id, ar.name, ar.sort_name, ar.cover_art, ar.starred_at,
			       (SELECT COUNT(*) FROM albums al WHERE al.artist_id = ar.id)
			FROM artists ar
			WHERE ar.name LIKE ? COLLATE NOCASE
			ORDER BY ar.name COLLATE NOCASE LIMIT ? OFFSET ?`,
			like, artistCount, max(0, artistOffset))
		if err != nil {
			return nil, err
		}
	}
	if albumCount > 0 {
		var err error
		res.Albums, err = d.queryAlbums(ctx, albumSelect+`
			WHERE al.name LIKE ? COLLATE NOCASE OR COALESCE(ar.name,'') LIKE ? COLLATE NOCASE
			ORDER BY al.name COLLATE NOCASE LIMIT ? OFFSET ?`,
			like, like, albumCount, max(0, albumOffset))
		if err != nil {
			return nil, err
		}
	}
	if songCount > 0 {
		var err error
		res.Tracks, err = d.queryTracks(ctx, trackSelect+`
			WHERE t.title LIKE ? COLLATE NOCASE
			   OR COALESCE(ar.name,'') LIKE ? COLLATE NOCASE
			   OR COALESCE(al.name,'') LIKE ? COLLATE NOCASE
			ORDER BY t.title COLLATE NOCASE LIMIT ? OFFSET ?`,
			like, like, like, songCount, max(0, songOffset))
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

// Genres returns aggregated song/album counts per genre.
func (d *DB) Genres(ctx context.Context) ([]Genre, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT genre, COUNT(*) AS songs,
		       (SELECT COUNT(DISTINCT album_id) FROM tracks t2 WHERE t2.genre = t.genre COLLATE NOCASE)
		FROM tracks t
		WHERE genre <> ''
		GROUP BY genre COLLATE NOCASE
		ORDER BY genre COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Genre
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.Name, &g.SongCount, &g.AlbumCount); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// LastModified returns the newest updated_at across the library (for getIndexes).
func (d *DB) LastModified(ctx context.Context) int64 {
	var v sql.NullInt64
	_ = d.QueryRowContext(ctx, `
		SELECT MAX(updated_at) FROM (
			SELECT MAX(updated_at) AS updated_at FROM artists
			UNION ALL SELECT MAX(updated_at) FROM albums
			UNION ALL SELECT MAX(updated_at) FROM tracks
		)`).Scan(&v)
	return v.Int64
}

// Starred returns the user's starred artists, albums, and tracks.
func (d *DB) Starred(ctx context.Context, userID string) ([]Artist, []Album, []Track, error) {
	artists, err := d.queryArtists(ctx, `
		SELECT ar.id, ar.name, ar.sort_name, ar.cover_art, ua.starred_at,
		       (SELECT COUNT(*) FROM albums al WHERE al.artist_id = ar.id)
		FROM artists ar
		JOIN user_annotations ua ON ua.item_id = ar.id AND ua.kind = 'artist'
		WHERE ua.user_id = ? AND ua.starred_at IS NOT NULL
		ORDER BY ua.starred_at DESC`, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	albums, err := d.queryAlbums(ctx, albumSelect+`
		JOIN user_annotations ua ON ua.item_id = al.id AND ua.kind = 'album'
		WHERE ua.user_id = ? AND ua.starred_at IS NOT NULL
		ORDER BY ua.starred_at DESC`, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	tracks, err := d.queryTracks(ctx, trackSelect+`
		JOIN user_annotations ua ON ua.item_id = t.id AND ua.kind = 'track'
		WHERE ua.user_id = ? AND ua.starred_at IS NOT NULL
		ORDER BY ua.starred_at DESC`, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	return artists, albums, tracks, nil
}

// ---------------------------------------------------------- annotations ----

// Annotation is one user's rating/star for an item.
type Annotation struct {
	Rating    int
	StarredAt *int64
}

// Annotations loads a user's annotations for a set of item ids of one kind.
func (d *DB) Annotations(ctx context.Context, userID, kind string, ids []string) (map[string]Annotation, error) {
	out := make(map[string]Annotation, len(ids))
	if userID == "" || len(ids) == 0 {
		return out, nil
	}
	// SQLite's default host-parameter limit is 999; a long playlist would
	// otherwise fail the whole decoration and silently show global values.
	const chunk = 500
	for start := 0; start < len(ids); start += chunk {
		end := start + chunk
		if end > len(ids) {
			end = len(ids)
		}
		part := ids[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, 0, len(part)+2)
		args = append(args, userID, kind)
		for _, id := range part {
			args = append(args, id)
		}
		rows, err := d.QueryContext(ctx,
			`SELECT item_id, rating, starred_at FROM user_annotations
			 WHERE user_id = ? AND kind = ? AND item_id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var (
				id      string
				rating  int
				starred sql.NullInt64
			)
			if err := rows.Scan(&id, &rating, &starred); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = Annotation{Rating: rating, StarredAt: scanInt64Ptr(starred)}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// SetStar sets or clears a user's star for an artist, album, or track.
func (d *DB) SetStar(ctx context.Context, userID, kind, id string, starred bool) error {
	var table string
	switch kind {
	case "track":
		table = "tracks"
	case "album":
		table = "albums"
	case "artist":
		table = "artists"
	default:
		return fmt.Errorf("unknown star kind %q", kind)
	}
	if userID == "" {
		return fmt.Errorf("star requires a user")
	}
	var exists int
	if err := d.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var val any
	if starred {
		val = time.Now().Unix()
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO user_annotations (user_id, kind, item_id, starred_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, kind, item_id) DO UPDATE SET starred_at = excluded.starred_at`,
		userID, kind, id, val)
	return err
}

// SetRating sets a 0..5 per-user rating on a track.
func (d *DB) SetRating(ctx context.Context, userID, trackID string, rating int) error {
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}
	if userID == "" {
		return fmt.Errorf("rating requires a user")
	}
	var exists int
	if err := d.QueryRowContext(ctx, `SELECT 1 FROM tracks WHERE id = ?`, trackID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO user_annotations (user_id, kind, item_id, rating)
		VALUES (?, 'track', ?, ?)
		ON CONFLICT(user_id, kind, item_id) DO UPDATE SET rating = excluded.rating`,
		userID, trackID, rating)
	return err
}

// RecordScrobble increments play counts and writes a playback event.
// RecordScrobble records one play (or a now-playing ping) and keeps the
// counters consistent.
//
// The same play can arrive more than once: a Subsonic scrobble plus an
// OpenSubsonic reportPlayback, or our own now-playing ping followed by a
// stopped report. Any recent event for the same user+track is therefore merged
// instead of duplicated, and `counted` guarantees the counters move once.
func (d *DB) RecordScrobble(ctx context.Context, eventID, userID, trackID, sessionID string, playedMS int64, submission bool) error {
	_, err := d.RecordScrobbleCounted(ctx, eventID, userID, trackID, sessionID, playedMS, submission)
	return err
}

// RecordScrobbleCounted is RecordScrobble plus whether this call flipped the
// play from uncounted to counted. External scrobbling uses that to submit each
// listen to Last.fm exactly once, no matter how many reports a client sends.
func (d *DB) RecordScrobbleCounted(ctx context.Context, eventID, userID, trackID, sessionID string, playedMS int64, submission bool) (bool, error) {
	counted := false
	err := d.InTx(ctx, func(tx *sql.Tx) error {
		var duration int64
		if err := tx.QueryRowContext(ctx, `SELECT duration_ms FROM tracks WHERE id = ?`, trackID).Scan(&duration); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		now := time.Now().Unix()
		const mergeWindow = 30 * 60 // seconds

		var (
			existingID      string
			existingPlayed  int64
			existingCounted int
			existingWasSkip int
		)
		err := tx.QueryRowContext(ctx, `
			SELECT id, played_ms, counted, was_skipped FROM playback_events
			WHERE user_id = ? AND track_id = ? AND started_at >= ?
			ORDER BY started_at DESC LIMIT 1`,
			userID, trackID, now-mergeWindow).Scan(&existingID, &existingPlayed, &existingCounted, &existingWasSkip)

		if err == nil {
			played := existingPlayed
			if playedMS > played {
				played = playedMS
			}
			ratio, skipped := completion(played, duration)
			if _, err := tx.ExecContext(ctx, `
				UPDATE playback_events
				SET played_ms = ?, completion_ratio = ?, was_skipped = ?, last_report_at = ?
				WHERE id = ?`, played, ratio, boolInt(skipped), now, existingID); err != nil {
				return err
			}
			if submission && existingCounted == 0 {
				if _, err := tx.ExecContext(ctx,
					`UPDATE playback_events SET counted = 1 WHERE id = ?`, existingID); err != nil {
					return err
				}
				if err := bumpCounters(ctx, tx, trackID, skipped, now); err != nil {
					return err
				}
				counted = true
			} else if submission && existingCounted == 1 && existingWasSkip == 1 && !skipped {
				// A client reported a skip, then resumed and finished the
				// same track. Move the counter from skip to play instead of
				// leaving a completed listen suppressed forever.
				if _, err := tx.ExecContext(ctx, `
					UPDATE tracks SET skip_count = MAX(0, skip_count - 1),
						play_count = play_count + 1, last_played_at = ? WHERE id = ?`,
					now, trackID); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		ratio, skipped := completion(playedMS, duration)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted, last_report_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
			eventID, userID, trackID, now, playedMS, duration, ratio, boolInt(skipped), sessionID, now); err != nil {
			return err
		}
		if !submission {
			return nil
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE playback_events SET counted = 1 WHERE id = ?`, eventID); err != nil {
			return err
		}
		if err := bumpCounters(ctx, tx, trackID, skipped, now); err != nil {
			return err
		}
		counted = true
		return nil
	})
	return counted, err
}

// completion derives the ratio and whether a play counts as a skip.
func completion(playedMS, durationMS int64) (float64, bool) {
	ratio := 0.0
	if durationMS > 0 {
		ratio = float64(playedMS) / float64(durationMS)
	}
	// A client can report a position past the end (or a longer duration than
	// the scanner probed); completion is a 0..1 fraction.
	if ratio > 1 {
		ratio = 1
	}
	if ratio < 0 {
		ratio = 0
	}
	// A bare scrobble carries no position; treat it as a completed play rather
	// than a skip.
	skipped := playedMS > 0 && ratio < 0.25
	return ratio, skipped
}

func bumpCounters(ctx context.Context, tx *sql.Tx, trackID string, skipped bool, now int64) error {
	if skipped {
		_, err := tx.ExecContext(ctx, `UPDATE tracks SET skip_count = skip_count + 1 WHERE id = ?`, trackID)
		return err
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE tracks SET play_count = play_count + 1, last_played_at = ? WHERE id = ?`, now, trackID)
	return err
}

func (d *DB) ScanStatus(ctx context.Context) (*ScanStatus, error) {
	var (
		s        ScanStatus
		scanning int
		last     sql.NullInt64
		started  sql.NullInt64
	)
	err := d.QueryRowContext(ctx, `
		SELECT scanning, count, last_scan, started_at, current, error FROM scan_state WHERE id = 1`).
		Scan(&scanning, &s.Count, &last, &started, &s.Current, &s.Error)
	if err != nil {
		return nil, err
	}
	s.Scanning = scanning == 1
	s.LastScan = scanInt64Ptr(last)
	s.StartedAt = scanInt64Ptr(started)
	return &s, nil
}

// ResetScanRunning clears a stale in-progress flag left by a crash or SIGKILL.
// It is called once at startup before any scan can begin.
func (d *DB) ResetScanRunning(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `UPDATE scan_state SET scanning = 0 WHERE id = 1 AND scanning <> 0`)
	return err
}

// SetScanRunning toggles the scanning flag and start time.
func (d *DB) SetScanRunning(ctx context.Context, running bool) error {
	now := time.Now().Unix()
	if running {
		_, err := d.ExecContext(ctx, `
			UPDATE scan_state SET scanning = 1, started_at = ?, count = 0, error = '', current = '' WHERE id = 1`, now)
		return err
	}
	_, err := d.ExecContext(ctx, `UPDATE scan_state SET scanning = 0, last_scan = ? WHERE id = 1`, now)
	return err
}

// UpdateScanProgress records the running counter and current file.
func (d *DB) UpdateScanProgress(ctx context.Context, count int64, current string) error {
	_, err := d.ExecContext(ctx, `UPDATE scan_state SET count = ?, current = ? WHERE id = 1`, count, current)
	return err
}

// SetScanError stores a fatal scan error for getScanStatus.
func (d *DB) SetScanError(ctx context.Context, msg string) error {
	_, err := d.ExecContext(ctx, `UPDATE scan_state SET error = ? WHERE id = 1`, msg)
	return err
}

// ------------------------------------------------------------- play queue ----

// SavePlayQueue replaces a user's queue atomically and records the cursor.
func (d *DB) SavePlayQueue(ctx context.Context, userID string, trackIDs []string, currentIndex int, positionMS int64) error {
	if currentIndex < 0 || currentIndex >= len(trackIDs) {
		currentIndex = 0
	}
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM play_queue WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for i, id := range trackIDs {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO play_queue (user_id, position, track_id) VALUES (?, ?, ?)`, userID, i, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO play_queue_meta (user_id, current_index, position_ms, changed_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET current_index = excluded.current_index,
				position_ms = excluded.position_ms, changed_at = excluded.changed_at`,
			userID, currentIndex, positionMS, time.Now().Unix())
		return err
	})
}

// ClearPlayQueue empties a user's saved queue, including its cursor metadata.
func (d *DB) ClearPlayQueue(ctx context.Context, userID string) error {
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM play_queue WHERE user_id = ?`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM play_queue_meta WHERE user_id = ?`, userID)
		return err
	})
}

// GetPlayQueue returns the stored queue in order plus its cursor.
func (d *DB) GetPlayQueue(ctx context.Context, userID string) ([]Track, int, int64, error) {
	tracks, err := d.queryTracks(ctx, trackSelect+`
		JOIN play_queue q ON q.track_id = t.id
		WHERE q.user_id = ?
		ORDER BY q.position`, userID)
	if err != nil {
		return nil, 0, 0, err
	}

	var current int
	var position int64
	err = d.QueryRowContext(ctx,
		`SELECT current_index, position_ms FROM play_queue_meta WHERE user_id = ?`, userID).
		Scan(&current, &position)
	if errors.Is(err, sql.ErrNoRows) {
		return tracks, 0, 0, nil
	}
	return tracks, current, position, err
}

// PlayQueueChangedAt returns when the stored queue last moved. Clients require
// a `changed` timestamp even for an empty queue, and "now" would make every
// poll look like a change.
func (d *DB) PlayQueueChangedAt(ctx context.Context, userID string) (int64, error) {
	var changed int64
	err := d.QueryRowContext(ctx,
		`SELECT changed_at FROM play_queue_meta WHERE user_id = ?`, userID).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return changed, err
}

// SetNowPlaying replaces a user's current track. The previous row is deleted in
// the same transaction: a user is playing exactly one song, and leaving the old
// row behind made getNowPlaying show the same person twice (and the wrong
// "current" track) for five minutes.
func (d *DB) SetNowPlaying(ctx context.Context, userID, trackID, client string, positionMS int64) error {
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM now_playing WHERE user_id = ? AND track_id <> ?`, userID, trackID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO now_playing (user_id, track_id, started_at, position_ms, client)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(user_id, track_id) DO UPDATE SET started_at = excluded.started_at,
				position_ms = excluded.position_ms, client = excluded.client`,
			userID, trackID, time.Now().Unix(), positionMS, client)
		return err
	})
}

// NowPlayingEntry is a now-playing row joined with track data.
type NowPlayingEntry struct {
	Track      Track
	Username   string
	MinutesAgo int
	PlayerName string
}

// ListNowPlaying returns entries newer than `since` (unix seconds).
func (d *DB) ListNowPlaying(ctx context.Context, since int64) ([]NowPlayingEntry, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT u.username, n.started_at, n.client,
		       t.id, COALESCE(t.album_id,''), COALESCE(al.name,''), COALESCE(t.artist_id,''), COALESCE(ar.name,''),
		       t.title, t.sort_title, t.track_number, t.disc_number, COALESCE(t.year,0), t.genre,
		       t.duration_ms, t.bitrate, t.sample_rate, t.channels, t.bit_depth, t.format, t.file_path,
		       t.file_mtime, t.file_size, t.replaygain_track_db, t.play_count, t.skip_count,
		       t.last_played_at, t.rating, t.starred_at, t.created_at, t.updated_at
		FROM now_playing n
		JOIN users u ON u.id = n.user_id
		JOIN tracks t ON t.id = n.track_id
		LEFT JOIN albums al ON al.id = t.album_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE n.started_at >= ?
		ORDER BY n.started_at DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []NowPlayingEntry
	for rows.Next() {
		var (
			e            NowPlayingEntry
			started      int64
			year, lp, st sql.NullInt64
			rg           sql.NullFloat64
		)
		if err := rows.Scan(&e.Username, &started, &e.PlayerName,
			&e.Track.ID, &e.Track.AlbumID, &e.Track.AlbumName, &e.Track.ArtistID, &e.Track.ArtistName,
			&e.Track.Title, &e.Track.SortTitle, &e.Track.TrackNumber, &e.Track.DiscNumber, &year, &e.Track.Genre,
			&e.Track.DurationMS, &e.Track.Bitrate, &e.Track.SampleRate, &e.Track.Channels, &e.Track.BitDepth,
			&e.Track.Format, &e.Track.FilePath, &e.Track.FileMTime, &e.Track.FileSize, &rg,
			&e.Track.PlayCount, &e.Track.SkipCount, &lp, &e.Track.Rating, &st,
			&e.Track.CreatedAt, &e.Track.UpdatedAt); err != nil {
			return nil, err
		}
		e.Track.Year = int(year.Int64)
		e.Track.ReplayGainDB = scanFloatPtr(rg)
		e.Track.LastPlayedAt = scanInt64Ptr(lp)
		e.Track.StarredAt = scanInt64Ptr(st)
		e.MinutesAgo = int((time.Now().Unix() - started) / 60)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- helpers ----

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableStringVal(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

func nullableFloat(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// QueryTracksPage returns tracks ordered by title, for the Web UI library view.
func (d *DB) QueryTracksPage(ctx context.Context, limit, offset int) ([]Track, error) {
	if limit <= 0 {
		limit = 100
	}
	return d.queryTracks(ctx, trackSelect+`
		ORDER BY t.sort_title COLLATE NOCASE, t.id
		LIMIT ? OFFSET ?`, limit, offset)
}

// CountTracks returns the number of tracks in the library.
func (d *DB) CountTracks(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT count(*) FROM tracks`).Scan(&n)
	return n, err
}

// FindUserByID loads a user by primary key.
func (d *DB) FindUserByID(ctx context.Context, id string) (*User, error) {
	row := d.QueryRowContext(ctx, `
		SELECT id, username, password_enc, COALESCE(password_hash, ''), is_admin, enabled, session_version, created_at
		FROM users WHERE id = ?`, id)
	return d.scanUser(row)
}
