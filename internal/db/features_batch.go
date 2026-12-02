package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// FeaturesByTrackIDs loads audio features for a batch of tracks in one query.
// Missing tracks are simply absent from the map.
func (d *DB) FeaturesByTrackIDs(ctx context.Context, ids []string) (map[string]AudioFeatures, error) {
	out := make(map[string]AudioFeatures, len(ids))
	const batch = 400 // stay well under SQLite's variable limit

	for start := 0; start < len(ids); start += batch {
		end := start + batch
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}

		if err := d.scanFeatureBatch(ctx, placeholders, args, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *DB) scanFeatureBatch(ctx context.Context, placeholders string, args []any, out map[string]AudioFeatures) error {
	rows, err := d.QueryContext(ctx, `
		SELECT track_id, bpm, bpm_confidence, musical_key, key_index, key_is_minor,
		       key_confidence, lufs_integrated, dynamic_range, energy, brightness,
		       acousticness, vocal_presence, spectral_centroid, spectral_rolloff,
		       zcr, peak, band_shares, analyzer, analyzed_at
		FROM track_audio_features
		WHERE track_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			f                              AudioFeatures
			bpm, bpmConf, keyConf          sql.NullFloat64
			lufs, dr, energy, brightness   sql.NullFloat64
			acoustic, vocal                sql.NullFloat64
			centroid, rolloff, zcr, peak   sql.NullFloat64
			key                            sql.NullString
			keyIndex, keyMinor, analyzedAt sql.NullInt64
			bands                          sql.NullString
		)
		if err := rows.Scan(&f.TrackID, &bpm, &bpmConf, &key, &keyIndex, &keyMinor,
			&keyConf, &lufs, &dr, &energy, &brightness, &acoustic, &vocal,
			&centroid, &rolloff, &zcr, &peak, &bands, &f.Analyzer, &analyzedAt); err != nil {
			return err
		}
		f.BPM = scanFloatPtr(bpm)
		f.BPMConfidence = scanFloatPtr(bpmConf)
		f.MusicalKey = nullString(key)
		f.KeyIndex = scanIntPtr(keyIndex)
		if keyMinor.Valid {
			minor := keyMinor.Int64 != 0
			f.KeyIsMinor = &minor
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
		out[f.TrackID] = f
	}
	return rows.Err()
}

func decodeBandShares(raw string) []float64 {
	if raw == "" {
		return nil
	}
	var shares []float64
	if err := json.Unmarshal([]byte(raw), &shares); err != nil {
		return nil
	}
	return shares
}
