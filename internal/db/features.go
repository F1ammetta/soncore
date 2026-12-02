package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// AudioFeatures is one row of track_audio_features plus the track identity the
// analytical pipeline needs.
type AudioFeatures struct {
	TrackID string

	BPM           *float64
	BPMConfidence *float64
	// MusicalKey is the Camelot code, e.g. "8A".
	MusicalKey    string
	KeyIndex      *int
	KeyIsMinor    *bool
	KeyConfidence *float64

	LUFSIntegrated *float64
	DynamicRange   *float64
	Energy         *float64
	Brightness     *float64
	Acousticness   *float64
	VocalPresence  *float64

	SpectralCentroid *float64
	SpectralRolloff  *float64
	ZCR              *float64
	Peak             *float64

	// BandShares is the relative energy per octave band (8 values summing to
	// ~1). Stored as JSON because it is a fixed-width tuple that no query
	// filters on individually.
	BandShares []float64

	// Analyzer identifies the producer: "soncore-dsp", or a skip marker such
	// as "unsupported:opus" so the track is not retried on every scan.
	Analyzer   string
	AnalyzedAt int64
}

// AnalyzerName is the label written for successful analyses.
const AnalyzerName = "soncore-dsp"

// AnalyzerVersion identifies the DSP recipe that produced a row.
//
// Bump it whenever a descriptor changes meaning or a new one is added: rows
// written by an older version are deleted at boot and recomputed.
//
//	1: first versioned schema (band shares)
//	2: tempo is no longer octave-folded (the 67 -> 134 bug)
const AnalyzerVersion = 2

// UpsertAudioFeatures writes (or replaces) the analysis row for a track.
// CountAudioFeatures reports how many tracks carry an analysis row.
func (d *DB) CountAudioFeatures(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(1) FROM track_audio_features`).Scan(&n)
	return n, err
}

func (d *DB) UpsertAudioFeatures(ctx context.Context, f AudioFeatures) error {
	analyzer := f.Analyzer
	if analyzer == "" {
		analyzer = AnalyzerName
	}
	analyzedAt := f.AnalyzedAt
	if analyzedAt == 0 {
		analyzedAt = time.Now().Unix()
	}

	var bands any
	if len(f.BandShares) > 0 {
		encoded, err := json.Marshal(f.BandShares)
		if err != nil {
			return err
		}
		bands = string(encoded)
	}

	_, err := d.ExecContext(ctx, `
		INSERT INTO track_audio_features (
			track_id, bpm, bpm_confidence, musical_key, key_index, key_is_minor, key_confidence,
			lufs_integrated, dynamic_range, energy, brightness, acousticness, vocal_presence,
			spectral_centroid, spectral_rolloff, zcr, peak, band_shares, analyzer, analyzed_at,
			analyzer_version
		) VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(track_id) DO UPDATE SET
			bpm = excluded.bpm,
			bpm_confidence = excluded.bpm_confidence,
			musical_key = excluded.musical_key,
			key_index = excluded.key_index,
			key_is_minor = excluded.key_is_minor,
			key_confidence = excluded.key_confidence,
			lufs_integrated = excluded.lufs_integrated,
			dynamic_range = excluded.dynamic_range,
			energy = excluded.energy,
			brightness = excluded.brightness,
			acousticness = excluded.acousticness,
			vocal_presence = excluded.vocal_presence,
			spectral_centroid = excluded.spectral_centroid,
			spectral_rolloff = excluded.spectral_rolloff,
			zcr = excluded.zcr,
			peak = excluded.peak,
			band_shares = excluded.band_shares,
			analyzer = excluded.analyzer,
			analyzed_at = excluded.analyzed_at,
			analyzer_version = excluded.analyzer_version`,
		f.TrackID, nullableFloat(f.BPM), nullableFloat(f.BPMConfidence), f.MusicalKey,
		nullableInt(f.KeyIndex), nullableBool(f.KeyIsMinor), nullableFloat(f.KeyConfidence),
		nullableFloat(f.LUFSIntegrated), nullableFloat(f.DynamicRange), nullableFloat(f.Energy),
		nullableFloat(f.Brightness), nullableFloat(f.Acousticness), nullableFloat(f.VocalPresence),
		nullableFloat(f.SpectralCentroid), nullableFloat(f.SpectralRolloff), nullableFloat(f.ZCR),
		nullableFloat(f.Peak), bands, analyzer, analyzedAt, AnalyzerVersion,
	)
	return err
}

// GetAudioFeatures returns the analysis row for a track, or ErrNotFound.
func (d *DB) GetAudioFeatures(ctx context.Context, trackID string) (*AudioFeatures, error) {
	var (
		f          AudioFeatures
		bpm        sql.NullFloat64
		bpmConf    sql.NullFloat64
		key        sql.NullString
		keyIndex   sql.NullInt64
		keyMinor   sql.NullInt64
		keyConf    sql.NullFloat64
		lufs       sql.NullFloat64
		dr         sql.NullFloat64
		energy     sql.NullFloat64
		brightness sql.NullFloat64
		acoustic   sql.NullFloat64
		vocal      sql.NullFloat64
		centroid   sql.NullFloat64
		rolloff    sql.NullFloat64
		zcr        sql.NullFloat64
		peak       sql.NullFloat64
		bands      sql.NullString
		analyzedAt sql.NullInt64
	)
	err := d.QueryRowContext(ctx, `
		SELECT bpm, bpm_confidence, musical_key, key_index, key_is_minor, key_confidence,
		       lufs_integrated, dynamic_range, energy, brightness, acousticness, vocal_presence,
		       spectral_centroid, spectral_rolloff, zcr, peak, band_shares, analyzer, analyzed_at
		FROM track_audio_features
		WHERE track_id = ?`, trackID).
		Scan(&bpm, &bpmConf, &key, &keyIndex, &keyMinor, &keyConf, &lufs, &dr, &energy,
			&brightness, &acoustic, &vocal, &centroid, &rolloff, &zcr, &peak, &bands,
			&f.Analyzer, &analyzedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	f.TrackID = trackID
	f.BPM = scanFloatPtr(bpm)
	f.BPMConfidence = scanFloatPtr(bpmConf)
	f.MusicalKey = nullString(key)
	f.KeyIndex = scanIntPtr(keyIndex)
	if keyMinor.Valid {
		v := keyMinor.Int64 != 0
		f.KeyIsMinor = &v
	}
	f.KeyConfidence = scanFloatPtr(keyConf)
	f.LUFSIntegrated = scanFloatPtr(lufs)
	f.DynamicRange = scanFloatPtr(dr)
	f.Energy = scanFloatPtr(energy)
	f.Brightness = scanFloatPtr(brightness)
	f.Acousticness = scanFloatPtr(acoustic)
	f.VocalPresence = scanFloatPtr(vocal)
	f.SpectralCentroid = scanFloatPtr(centroid)
	f.SpectralRolloff = scanFloatPtr(rolloff)
	f.ZCR = scanFloatPtr(zcr)
	f.Peak = scanFloatPtr(peak)
	f.BandShares = decodeBandShares(nullString(bands))
	if analyzedAt.Valid {
		f.AnalyzedAt = analyzedAt.Int64
	}
	return &f, nil
}

// TrackRef is the minimal identity needed to queue an analysis job.
type TrackRef struct {
	ID   string
	Path string
}

// TracksNeedingAnalysis returns up to limit tracks that have no analysis row.
// Tracks marked with a skip analyzer (e.g. "unsupported:opus") are excluded so
// they are not retried forever.
func (d *DB) TracksNeedingAnalysis(ctx context.Context, limit int) ([]TrackRef, error) {
	if limit <= 0 {
		limit = 256
	}
	rows, err := d.QueryContext(ctx, `
		SELECT t.id, t.file_path
		FROM tracks t
		LEFT JOIN track_audio_features f ON f.track_id = t.id
		WHERE f.track_id IS NULL
		ORDER BY t.created_at ASC, t.id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TrackRef
	for rows.Next() {
		var r TrackRef
		if err := rows.Scan(&r.ID, &r.Path); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountTracksNeedingAnalysis reports how many tracks are still unanalyzed.
func (d *DB) CountTracksNeedingAnalysis(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `
		SELECT COUNT(1)
		FROM tracks t
		LEFT JOIN track_audio_features f ON f.track_id = t.id
		WHERE f.track_id IS NULL`).Scan(&n)
	return n, err
}

// InvalidateOutdatedAnalysis deletes rows produced by an older DSP version.
// Returns the number of rows removed. Skip markers ("unsupported:<ext>") are
// included on purpose: a new kernel may well decode them.
func (d *DB) InvalidateOutdatedAnalysis(ctx context.Context) (int64, error) {
	res, err := d.ExecContext(ctx,
		`DELETE FROM track_audio_features WHERE analyzer_version < ?`, AnalyzerVersion)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return n, err
}

// DeleteAudioFeatures removes the analysis row for a track, forcing a re-run
// (used when the analyzer version changes).
func (d *DB) DeleteAudioFeatures(ctx context.Context, trackID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM track_audio_features WHERE track_id = ?`, trackID)
	return err
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableBool(v *bool) any {
	if v == nil {
		return nil
	}
	return boolInt(*v)
}
