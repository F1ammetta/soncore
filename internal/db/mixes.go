package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Mix is a saved smart mix (a persisted vibe definition, not its tracks).
type Mix struct {
	ID                  string   `json:"id"`
	UserID              string   `json:"userId,omitempty"`
	Name                string   `json:"name"`
	PromptText          string   `json:"promptText,omitempty"`
	SeedArtistIDs       []string `json:"seedArtistIds"`
	IncludeArtistIDs    []string `json:"includeArtistIds"`
	EnergyMin           *float64 `json:"energyMin,omitempty"`
	EnergyMax           *float64 `json:"energyMax,omitempty"`
	BPMMin              *float64 `json:"bpmMin,omitempty"`
	BPMMax              *float64 `json:"bpmMax,omitempty"`
	DiversityFactor     float64  `json:"diversityFactor"`
	RefreshIntervalMins int      `json:"refreshIntervalMins"`
	UpdatedAt           int64    `json:"updatedAt"`
}

// ListMixes returns mixes owned by the user plus global ones (user_id NULL).
func (d *DB) ListMixes(ctx context.Context, userID string) ([]Mix, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, COALESCE(user_id, ''), name, prompt_text, seed_artist_ids,
		       include_artist_ids, energy_min, energy_max, bpm_min, bpm_max,
		       diversity_factor, refresh_interval_mins, updated_at
		FROM smart_mixes
		WHERE user_id IS NULL OR user_id = ?
		ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Mix
	for rows.Next() {
		m, err := scanMix(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// GetMix loads one mix, scoped to the user (global mixes are visible to all).
func (d *DB) GetMix(ctx context.Context, id, userID string) (*Mix, error) {
	row := d.QueryRowContext(ctx, `
		SELECT id, COALESCE(user_id, ''), name, prompt_text, seed_artist_ids,
		       include_artist_ids, energy_min, energy_max, bpm_min, bpm_max,
		       diversity_factor, refresh_interval_mins, updated_at
		FROM smart_mixes
		WHERE id = ? AND (user_id IS NULL OR user_id = ?)`, id, userID)
	m, err := scanMix(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

// CreateMix inserts a mix and returns its id.
func (d *DB) CreateMix(ctx context.Context, m Mix) error {
	seeds, _ := json.Marshal(nonNil(m.SeedArtistIDs))
	includes, _ := json.Marshal(nonNil(m.IncludeArtistIDs))
	_, err := d.ExecContext(ctx, `
		INSERT INTO smart_mixes (
			id, user_id, name, prompt_text, seed_artist_ids, include_artist_ids,
			energy_min, energy_max, bpm_min, bpm_max, diversity_factor,
			refresh_interval_mins, cached_track_ids, updated_at
		) VALUES (NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?)`,
		m.ID, m.UserID, m.Name, m.PromptText, string(seeds), string(includes),
		nullableFloat(m.EnergyMin), nullableFloat(m.EnergyMax),
		nullableFloat(m.BPMMin), nullableFloat(m.BPMMax),
		m.DiversityFactor, m.RefreshIntervalMins, time.Now().Unix())
	return err
}

// UpdateMix rewrites the editable fields of a mix.
func (d *DB) UpdateMix(ctx context.Context, m Mix) error {
	seeds, _ := json.Marshal(nonNil(m.SeedArtistIDs))
	includes, _ := json.Marshal(nonNil(m.IncludeArtistIDs))
	res, err := d.ExecContext(ctx, `
		UPDATE smart_mixes SET
			name = ?, prompt_text = ?, seed_artist_ids = ?, include_artist_ids = ?,
			energy_min = ?, energy_max = ?, bpm_min = ?, bpm_max = ?,
			diversity_factor = ?, refresh_interval_mins = ?, updated_at = ?
		WHERE id = ?`,
		m.Name, m.PromptText, string(seeds), string(includes),
		nullableFloat(m.EnergyMin), nullableFloat(m.EnergyMax),
		nullableFloat(m.BPMMin), nullableFloat(m.BPMMax),
		m.DiversityFactor, m.RefreshIntervalMins, time.Now().Unix(), m.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMix removes a mix owned by the user.
func (d *DB) DeleteMix(ctx context.Context, id, userID string) error {
	res, err := d.ExecContext(ctx,
		`DELETE FROM smart_mixes WHERE id = ? AND (user_id IS NULL OR user_id = ?)`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanMix(row interface{ Scan(...any) error }) (*Mix, error) {
	var (
		m                    Mix
		prompt               sql.NullString
		seeds, includes      sql.NullString
		energyMin, energyMax sql.NullFloat64
		bpmMin, bpmMax       sql.NullFloat64
	)
	if err := row.Scan(&m.ID, &m.UserID, &m.Name, &prompt, &seeds, &includes,
		&energyMin, &energyMax, &bpmMin, &bpmMax,
		&m.DiversityFactor, &m.RefreshIntervalMins, &m.UpdatedAt); err != nil {
		return nil, err
	}
	m.PromptText = nullString(prompt)
	m.SeedArtistIDs = decodeStringSlice(nullString(seeds))
	m.IncludeArtistIDs = decodeStringSlice(nullString(includes))
	m.EnergyMin = scanFloatPtr(energyMin)
	m.EnergyMax = scanFloatPtr(energyMax)
	m.BPMMin = scanFloatPtr(bpmMin)
	m.BPMMax = scanFloatPtr(bpmMax)
	return &m, nil
}

func decodeStringSlice(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// MixPlaylistRef links a published playlist to its smart mix.
type MixPlaylistRef struct {
	MixID               string
	PlaylistID          string
	UserID              string
	RefreshIntervalMins int
	// UpdatedAt is the playlist's last regeneration (unix seconds).
	UpdatedAt int64
}

// PublishMixPlaylist creates or replaces a real Subsonic playlist for a mix.
//
// Subsonic has no dynamic playlists, so a mix becomes a snapshot that the
// server rewrites. The playlist is marked is_dynamic and linked through
// smart_mix_id, which is what the refresher looks at.
func (d *DB) PublishMixPlaylist(ctx context.Context, mixID, userID, name, comment string, trackIDs []string) (string, error) {
	now := time.Now().Unix()
	var id string

	err := d.InTx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `SELECT id FROM playlists WHERE smart_mix_id = ?`, mixID)
		switch err := row.Scan(&id); {
		case err == nil:
			if _, err := tx.ExecContext(ctx, `
				UPDATE playlists SET name = ?, comment = ?, updated_at = ? WHERE id = ?`,
				name, comment, now, id); err != nil {
				return err
			}
			return replacePlaylistItems(ctx, tx, id, trackIDs)

		case errors.Is(err, sql.ErrNoRows):
			id = uuid.NewString()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO playlists (id, user_id, name, comment, is_dynamic, smart_mix_id, created_at, updated_at)
				VALUES (?, NULLIF(?, ''), ?, ?, 1, ?, ?, ?)`,
				id, userID, name, comment, mixID, now, now); err != nil {
				return err
			}
			return replacePlaylistItems(ctx, tx, id, trackIDs)

		default:
			return err
		}
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// MixPlaylistID returns the playlist published for a mix, or ErrNotFound.
func (d *DB) MixPlaylistID(ctx context.Context, mixID string) (string, error) {
	var id string
	err := d.QueryRowContext(ctx,
		`SELECT id FROM playlists WHERE smart_mix_id = ?`, mixID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// DeleteMixPlaylist removes the playlist published for a mix.
func (d *DB) DeleteMixPlaylist(ctx context.Context, mixID string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM playlists WHERE smart_mix_id = ?`, mixID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PublishedMixPlaylists returns every playlist that is linked to a mix.
func (d *DB) PublishedMixPlaylists(ctx context.Context) ([]MixPlaylistRef, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT p.smart_mix_id, p.id, COALESCE(p.user_id, ''),
		       m.refresh_interval_mins, p.updated_at
		FROM playlists p
		JOIN smart_mixes m ON m.id = p.smart_mix_id
		WHERE p.smart_mix_id IS NOT NULL
		ORDER BY p.updated_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MixPlaylistRef
	for rows.Next() {
		var r MixPlaylistRef
		if err := rows.Scan(&r.MixID, &r.PlaylistID, &r.UserID,
			&r.RefreshIntervalMins, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetMixUnscoped loads a mix without an ownership check. Used by the refresher,
// which acts for all users.
func (d *DB) GetMixUnscoped(ctx context.Context, id string) (*Mix, error) {
	row := d.QueryRowContext(ctx, `
		SELECT id, COALESCE(user_id, ''), name, prompt_text, seed_artist_ids,
		       include_artist_ids, energy_min, energy_max, bpm_min, bpm_max,
		       diversity_factor, refresh_interval_mins, updated_at
		FROM smart_mixes WHERE id = ?`, id)
	m, err := scanMix(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

// Recommendation is one generated playlist row.
type Recommendation struct {
	ID                  string `json:"id"`
	UserID              string `json:"userId,omitempty"`
	Kind                string `json:"kind"`
	Key                 string `json:"key"`
	Name                string `json:"name"`
	PlaylistID          string `json:"playlistId"`
	TrackCount          int    `json:"trackCount"`
	RefreshIntervalMins int    `json:"refreshIntervalMins"`
	GeneratedAt         int64  `json:"generatedAt"`
	// Comment is the listener-facing reason, stored on the playlist so
	// Subsonic clients that show it (Symfonium) explain the playlist too.
	Comment string `json:"reason,omitempty"`
	// CoverArt is filled by the HTTP layer, which owns the id format.
	CoverArt string `json:"coverArt,omitempty"`
}

// SaveRecommendation upserts a recommendation row and its playlist.
func (d *DB) SaveRecommendation(ctx context.Context, rec Recommendation, trackIDs []string) (string, error) {
	now := time.Now().Unix()
	playlistID := rec.PlaylistID
	if playlistID == "" {
		// Reuse the id this key had before, even if the playlist was deleted in
		// the meantime. Clients import by id; a fresh id would create a copy.
		remembered, ok, err := d.PlaylistIDFor(ctx, rec.UserID, rec.Kind, rec.Key)
		if err != nil {
			return "", err
		}
		if ok {
			playlistID = remembered
		} else {
			playlistID = DeterministicPlaylistID(rec.UserID, rec.Kind, rec.Key)
		}
	}
	if err := d.RememberPlaylistID(ctx, rec.UserID, rec.Kind, rec.Key, playlistID); err != nil {
		return "", err
	}
	comment := rec.Comment
	if comment == "" {
		comment = "Soncore recommendation"
	}
	if err := d.UpsertDynamicPlaylist(ctx, playlistID, rec.UserID, rec.Name, comment, trackIDs); err != nil {
		return "", err
	}
	if rec.RefreshIntervalMins <= 0 {
		rec.RefreshIntervalMins = 1440
	}

	id := rec.ID
	if id == "" {
		id = uuid.NewString()
	}
	if _, err := d.ExecContext(ctx, `
		INSERT INTO recommendation_playlists (
			id, user_id, kind, key, name, playlist_id, track_count,
			refresh_interval_mins, generated_at
		) VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, kind, key) DO UPDATE SET
			name = excluded.name,
			playlist_id = excluded.playlist_id,
			track_count = excluded.track_count,
			refresh_interval_mins = excluded.refresh_interval_mins,
			generated_at = excluded.generated_at`,
		id, rec.UserID, rec.Kind, rec.Key, rec.Name, playlistID, len(trackIDs),
		rec.RefreshIntervalMins, now); err != nil {
		return "", err
	}
	return playlistID, nil
}

// ListRecommendations returns the user's generated playlists.
func (d *DB) ListRecommendations(ctx context.Context, userID string) ([]Recommendation, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT r.id, COALESCE(r.user_id, ''), r.kind, r.key, r.name, COALESCE(r.playlist_id, ''),
		       r.track_count, r.refresh_interval_mins, r.generated_at,
		       COALESCE(p.comment, '')
		FROM recommendation_playlists r
		LEFT JOIN playlists p ON p.id = r.playlist_id
		WHERE r.user_id = ?
		ORDER BY r.kind, r.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Recommendation
	for rows.Next() {
		var r Recommendation
		if err := rows.Scan(&r.ID, &r.UserID, &r.Kind, &r.Key, &r.Name,
			&r.PlaylistID, &r.TrackCount, &r.RefreshIntervalMins, &r.GeneratedAt, &r.Comment); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DueRecommendations returns rows whose refresh interval has elapsed.
func (d *DB) DueRecommendations(ctx context.Context, userID string, now int64) ([]Recommendation, error) {
	all, err := d.ListRecommendations(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []Recommendation
	for _, r := range all {
		if now >= r.GeneratedAt+int64(r.RefreshIntervalMins)*60 {
			out = append(out, r)
		}
	}
	return out, nil
}

// UsersWithRecommendations lists user ids that have generated playlists.
func (d *DB) UsersWithRecommendations(ctx context.Context) ([]string, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT DISTINCT user_id FROM recommendation_playlists WHERE user_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DeleteRecommendation removes a generated recommendation and its playlist.
func (d *DB) DeleteRecommendation(ctx context.Context, id string) error {
	var playlistID sql.NullString
	err := d.QueryRowContext(ctx,
		`SELECT playlist_id FROM recommendation_playlists WHERE id = ?`, id).Scan(&playlistID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recommendation_playlists WHERE id = ?`, id); err != nil {
			return err
		}
		if playlistID.Valid {
			_, err := tx.ExecContext(ctx, `DELETE FROM playlists WHERE id = ?`, playlistID.String)
			return err
		}
		return nil
	})
}

// ListUserIDs returns every user id, for background jobs that act per user.
func (d *DB) ListUserIDs(ctx context.Context) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT id FROM users WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
