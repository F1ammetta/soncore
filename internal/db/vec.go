package db

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
)

// VectorDim is the width of track_vectors.embedding. It must match
// `internal/similar.Dim` and the migration.
const VectorDim = 22

// init loads the sqlite-vec extension into every connection this driver opens.
// sqlite-vec is a compile-time dependency of the binary, so there is no
// runtime .so to find.
func init() { vec.Auto() }

// VectorBlob is a serialized embedding as stored in track_vectors.
//
// Keeping the raw blob is deliberate: it can be fed straight back into a kNN
// query without a decode/encode round trip.
type VectorBlob []byte

// VectorHit is one kNN result.
type VectorHit struct {
	TrackID  string
	Distance float64
	// Similarity is Distance converted to 0..1 (1 = identical).
	Similarity float64
}

// DistanceToSimilarity maps a normalized-L2 distance to a 0..1 similarity.
//
// Stored vectors are unit-length, so ||a-b||^2 = 2 - 2cos(a,b). Exact matches
// give 0 -> 1.0; the most different pair a 22-dim feature space can produce
// still gives a positive value, which is why the result is clamped.
func DistanceToSimilarity(distance float64) float64 {
	cosine := 1 - distance*distance/2
	return math.Max(0, math.Min(1, (cosine+1)/2))
}

// UpsertTrackVector serialises and stores an embedding for a track.
//
// vec0 does not implement UPSERT, so this is a DELETE+INSERT in one
// immediate transaction.
func (d *DB) UpsertTrackVector(ctx context.Context, trackID string, embedding []float32) error {
	if trackID == "" {
		return errors.New("db: empty track id")
	}
	if len(embedding) != VectorDim {
		return fmt.Errorf("db: embedding has %d dims, want %d", len(embedding), VectorDim)
	}
	blob, err := vec.SerializeFloat32(embedding)
	if err != nil {
		return fmt.Errorf("db: serialize embedding: %w", err)
	}
	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM track_vectors WHERE track_id = ?`, trackID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO track_vectors(track_id, embedding) VALUES (?, ?)`, trackID, blob)
		return err
	})
}

// DeleteTrackVector removes a track's embedding, if any.
func (d *DB) DeleteTrackVector(ctx context.Context, trackID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM track_vectors WHERE track_id = ?`, trackID)
	return err
}

// TrackVector returns the stored blob for a track, or ErrNotFound.
func (d *DB) TrackVector(ctx context.Context, trackID string) (VectorBlob, error) {
	var blob []byte
	err := d.QueryRowContext(ctx,
		`SELECT embedding FROM track_vectors WHERE track_id = ?`, trackID).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return VectorBlob(blob), nil
}

// SimilarTracks returns the k nearest tracks to seed, most similar first.
// limit is the number of rows requested from the index; the caller usually
// asks for limit+1 so the seed itself can be dropped.
func (d *DB) SimilarTracks(ctx context.Context, seed VectorBlob, limit int) ([]VectorHit, error) {
	if len(seed) == 0 {
		return nil, ErrNotFound
	}
	if limit < 1 {
		limit = 1
	}
	rows, err := d.QueryContext(ctx, `
		SELECT track_id, distance
		FROM track_vectors
		WHERE embedding MATCH ? AND k = ?
		ORDER BY distance`, []byte(seed), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []VectorHit
	for rows.Next() {
		var h VectorHit
		if err := rows.Scan(&h.TrackID, &h.Distance); err != nil {
			return nil, err
		}
		h.Similarity = DistanceToSimilarity(h.Distance)
		out = append(out, h)
	}
	return out, rows.Err()
}

// CountTrackVectors reports how many tracks have an embedding.
func (d *DB) CountTrackVectors(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT count(*) FROM track_vectors`).Scan(&n)
	return n, err
}

// TracksNeedingVectors returns analyzed tracks that have no embedding yet.
// Rows without any usable numeric feature are excluded so a backfill cannot
// spin on them forever.
func (d *DB) TracksNeedingVectors(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 256
	}
	rows, err := d.QueryContext(ctx, `
		SELECT f.track_id
		FROM track_audio_features f
		LEFT JOIN track_vectors v ON v.track_id = f.track_id
		WHERE v.track_id IS NULL
		  AND f.analyzer = 'soncore-dsp'
		  AND (f.bpm IS NOT NULL OR f.energy IS NOT NULL OR f.brightness IS NOT NULL)
		ORDER BY f.track_id
		LIMIT ?`, limit)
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

// DeserializeVector decodes a float32 blob produced by sqlite-vec.
func DeserializeVector(blob VectorBlob) ([]float32, error) {
	if len(blob)%4 != 0 {
		return nil, fmt.Errorf("db: vector blob is %d bytes, not a float32 array", len(blob))
	}
	out := make([]float32, len(blob)/4)
	for i := range out {
		bits := binary.LittleEndian.Uint32(blob[i*4:])
		out[i] = math.Float32frombits(bits)
	}
	return out, nil
}

// AllTrackVectors loads every acoustic vector. Used by the mix engine, which
// needs the whole candidate pool in one shot rather than per-track queries.
func (d *DB) AllTrackVectors(ctx context.Context) (map[string][]float32, error) {
	return d.allVectors(ctx, "track_vectors")
}

// AllTrackEmbeddings loads every CLAP embedding.
func (d *DB) AllTrackEmbeddings(ctx context.Context) (map[string][]float32, error) {
	return d.allVectors(ctx, "track_vectors_embed")
}

func (d *DB) allVectors(ctx context.Context, table string) (map[string][]float32, error) {
	// table is a package-internal constant, never user input.
	rows, err := d.QueryContext(ctx, `SELECT track_id, embedding FROM `+table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]float32)
	for rows.Next() {
		var (
			id   string
			blob []byte
		)
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		v, err := DeserializeVector(VectorBlob(blob))
		if err != nil {
			continue
		}
		out[id] = v
	}
	return out, rows.Err()
}

// SerializeVector encodes a float32 slice the way sqlite-vec expects, so
// callers (the vibe search) can pass a vector straight into a kNN query.
func SerializeVector(v []float32) (VectorBlob, error) {
	b, err := vec.SerializeFloat32(v)
	if err != nil {
		return nil, err
	}
	return VectorBlob(b), nil
}
