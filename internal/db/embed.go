package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
)

// EmbeddingDim is the width of track_vectors_embed.embedding (CLAP audio
// tower). It must match the migration and the model.
const EmbeddingDim = 512

// UpsertTrackEmbedding stores an embedding plus the model that produced it.
// Like track_vectors, vec0 has no UPSERT: DELETE + INSERT in one transaction.
func (d *DB) UpsertTrackEmbedding(ctx context.Context, trackID, model string, embedding []float32) error {
	if trackID == "" {
		return errors.New("db: empty track id")
	}
	if len(embedding) != EmbeddingDim {
		return fmt.Errorf("db: embedding has %d dims, want %d", len(embedding), EmbeddingDim)
	}
	blob, err := vec.SerializeFloat32(embedding)
	if err != nil {
		return fmt.Errorf("db: serialize embedding: %w", err)
	}
	now := time.Now().Unix()

	return d.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM track_vectors_embed WHERE track_id = ?`, trackID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO track_vectors_embed(track_id, embedding) VALUES (?, ?)`, trackID, blob); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO track_embeddings (track_id, model, dim, updated_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(track_id) DO UPDATE SET
				model = excluded.model, dim = excluded.dim, updated_at = excluded.updated_at`,
			trackID, model, len(embedding), now)
		return err
	})
}

// TrackEmbedding returns the stored embedding blob, or ErrNotFound.
func (d *DB) TrackEmbedding(ctx context.Context, trackID string) (VectorBlob, error) {
	var blob []byte
	err := d.QueryRowContext(ctx,
		`SELECT embedding FROM track_vectors_embed WHERE track_id = ?`, trackID).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return VectorBlob(blob), nil
}

// SimilarTracksByEmbedding queries the 512-d space.
func (d *DB) SimilarTracksByEmbedding(ctx context.Context, seed VectorBlob, limit int) ([]VectorHit, error) {
	if len(seed) == 0 {
		return nil, ErrNotFound
	}
	if limit < 1 {
		limit = 1
	}
	rows, err := d.QueryContext(ctx, `
		SELECT track_id, distance
		FROM track_vectors_embed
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

// CountTrackEmbeddings reports how many tracks are embedded.
func (d *DB) CountTrackEmbeddings(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT count(*) FROM track_vectors_embed`).Scan(&n)
	return n, err
}

// TracksNeedingEmbeddings returns analyzed tracks without an embedding for the
// given model. Restricting to analysed tracks keeps the queue meaningful: an
// unanalysed track has no acoustic fallback either.
func (d *DB) TracksNeedingEmbeddings(ctx context.Context, model string, limit int) ([]TrackRef, error) {
	if limit <= 0 {
		limit = 128
	}
	rows, err := d.QueryContext(ctx, `
		SELECT t.id, t.file_path
		FROM tracks t
		JOIN track_audio_features f ON f.track_id = t.id
		LEFT JOIN track_vectors_embed v ON v.track_id = t.id
		LEFT JOIN track_embeddings e ON e.track_id = t.id
		WHERE v.track_id IS NULL
		   OR (e.track_id IS NOT NULL AND e.model <> ?)
		ORDER BY t.created_at ASC, t.id ASC
		LIMIT ?`, model, limit)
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

// DeleteStaleEmbeddings removes embeddings produced by a different model.
// Called at boot so a model swap does not silently mix vector spaces.
func (d *DB) DeleteStaleEmbeddings(ctx context.Context, model string) (int64, error) {
	res, err := d.ExecContext(ctx, `
		DELETE FROM track_vectors_embed
		WHERE track_id IN (SELECT track_id FROM track_embeddings WHERE model <> ?)`, model)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := d.ExecContext(ctx, `DELETE FROM track_embeddings WHERE model <> ?`, model); err != nil {
		return n, err
	}
	return n, nil
}
