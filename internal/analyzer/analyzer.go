// Package analyzer runs the Rust DSP compute plane over indexed tracks and
// writes the results into track_audio_features.
//
// Concurrency model: a small pool of Go workers pulls jobs from a bounded
// channel. Analysis is CPU-bound and synchronous per call, so the pool size is
// deliberately tiny (1-2 on the N150) to leave headroom for streaming.
//
// Enqueue is lossy on purpose: if the queue is full the job is dropped, and the
// startup/periodic backfill picks the track up later from "no feature row".
// That keeps a scan from ever blocking on analysis.
package analyzer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"soncore/internal/db"
	"soncore/internal/dsp"
	"soncore/internal/similar"
)

// AnalyzeFunc is the compute entry point; injectable for tests.
type AnalyzeFunc func(path string) (dsp.Features, error)

// Stats is a snapshot of analyzer progress.
type Stats struct {
	Queued     int64
	Analyzed   int64
	Skipped    int64
	Failed     int64
	Embedded   int64
	Pending    int
	Running    int
	LastErrMsg string
}

// Analyzer is a bounded worker pool over dsp.Analyze.
type Analyzer struct {
	DB      *db.DB
	Log     *slog.Logger
	Workers int
	// Analyze is the compute entry point. Nil means "use dsp.Analyze", which
	// is resolved by Start. Tests inject their own function.
	Analyze AnalyzeFunc

	// Embedder, when non-nil, produces CLAP embeddings in addition to acoustic
	// features. The underlying ONNX session is mutable, so access is serialised
	// by embedMu.
	Embedder *dsp.Embedder
	embedMu  sync.Mutex

	// TextEmbedder is a separate ONNX session, so an interactive prompt never
	// queues behind a background audio embedding (~1.2 s per track).
	TextEmbedder *dsp.Embedder
	textMu       sync.Mutex

	queue chan job
	stop  chan struct{}

	queued   atomic.Int64
	analyzed atomic.Int64
	skipped  atomic.Int64
	failed   atomic.Int64
	embedded atomic.Int64
	running  atomic.Int64
	lastErr  atomic.Pointer[string]

	startOnce  sync.Once
	stopOnce   sync.Once
	wg         sync.WaitGroup
	triggering atomic.Bool
}

type job struct {
	TrackID string
	Path    string
}

// New builds an analyzer. workers < 1 is clamped to 1.
func New(database *db.DB, log *slog.Logger, workers int) *Analyzer {
	if workers < 1 {
		workers = 1
	}
	if log == nil {
		log = slog.Default()
	}
	a := &Analyzer{
		DB:      database,
		Log:     log,
		Workers: workers,
		// Deep enough to absorb a scan burst without unbounded memory.
		queue: make(chan job, workers*16),
		stop:  make(chan struct{}),
	}
	return a
}

// Available reports whether analysis can run: either a compute function was
// injected, or the Rust compute plane is linked.
func (a *Analyzer) Available() bool { return a.Analyze != nil || dsp.Available() }

// Start launches the worker pool. It does not enqueue anything: call Trigger
// (or Backfill) to queue pending tracks. It is safe to call twice.
func (a *Analyzer) Start(ctx context.Context) {
	a.startOnce.Do(func() {
		if a.Analyze == nil {
			if !dsp.Available() {
				a.Log.Warn("analysis disabled: Rust compute plane not linked (build with -tags soncore_dsp)")
				return
			}
			a.Analyze = dsp.Analyze
		}
		for i := 0; i < a.Workers; i++ {
			a.wg.Add(1)
			go a.worker(ctx)
		}
		// Enqueue is lossy, and a scan can finish long after the boot
		// backfill. Drain "needs analysis" periodically instead of relying on
		// a restart to find the tracks the queue dropped.
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			ticker := time.NewTicker(2 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-a.stop:
					return
				case <-ticker.C:
					a.Trigger(ctx)
				}
			}
		}()
	})
}

// Wait blocks until every worker has exited (used during shutdown).
func (a *Analyzer) Wait() { a.wg.Wait() }

// Stop signals the workers to exit and waits for in-flight work to finish.
// Safe to call multiple times and safe to call without Start.
func (a *Analyzer) Stop() {
	a.stopOnce.Do(func() { close(a.stop) })
	a.wg.Wait()
	a.embedMu.Lock()
	if a.Embedder != nil {
		a.Embedder.Close()
		a.Embedder = nil
	}
	a.embedMu.Unlock()

	a.textMu.Lock()
	if a.TextEmbedder != nil {
		a.TextEmbedder.Close()
		a.TextEmbedder = nil
	}
	a.textMu.Unlock()
}

// storeVector keeps track_vectors in step with track_audio_features. A row
// without usable features (e.g. an unsupported-format skip) clears any stale
// vector instead.
func (a *Analyzer) storeVector(ctx context.Context, trackID string, row *db.AudioFeatures) {
	v, ok := similar.Vector(row)
	if !ok {
		if err := a.DB.DeleteTrackVector(ctx, trackID); err != nil {
			a.Log.Debug("clear track vector", "track", trackID, "err", err)
		}
		return
	}
	if err := a.DB.UpsertTrackVector(ctx, trackID, v); err != nil {
		a.Log.Debug("store track vector", "track", trackID, "err", err)
	}
}

// BackfillVectors computes embeddings for analyzed tracks that predate the
// vector index (or whose embedding failed). It never decodes audio: the
// features are already in SQLite, so this is a cheap pass.
func (a *Analyzer) BackfillVectors(ctx context.Context) (int, error) {
	const batch = 500
	total := 0
	for {
		ids, err := a.DB.TracksNeedingVectors(ctx, batch)
		if err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return total, err
			}
			f, err := a.DB.GetAudioFeatures(ctx, id)
			if err != nil {
				continue
			}
			a.storeVector(ctx, id, f)
			total++
		}
	}
}

// embedTrack produces and stores a CLAP embedding for one track.
//
// The ONNX session is mutable, so inference is serialised. That is deliberate:
// it bounds memory and keeps a single model in RAM, and embeddings are a
// background job where throughput matters less than not competing with
// streaming.
func (a *Analyzer) embedTrack(ctx context.Context, trackID, path string) {
	// Re-analysis (e.g. an AnalyzerVersion bump) must not redo embeddings: the
	// audio did not change, and embedding is the expensive half. A changed file
	// has its embedding removed by trg_tracks_embedding_stale.
	if _, err := a.DB.TrackEmbedding(ctx, trackID); err == nil {
		return
	}

	// Hold the mutex across inference: Stop closes the session under the same
	// lock, so an in-flight embedding cannot race teardown.
	a.embedMu.Lock()
	if a.Embedder == nil {
		a.embedMu.Unlock()
		return
	}
	vec, err := a.Embedder.Embed(path)
	model := a.Embedder.Model()
	a.embedMu.Unlock()

	if err != nil {
		// Unsupported containers are already recorded by the analysis pass;
		// do not turn an embedding miss into a track-level failure.
		a.Log.Debug("embedding failed", "track", trackID, "path", path, "err", err)
		return
	}
	if err := a.DB.UpsertTrackEmbedding(ctx, trackID, model, vec); err != nil {
		a.Log.Warn("persist embedding", "track", trackID, "err", err)
		return
	}
	a.embedded.Add(1)
}

// EmbedText embeds a prompt into the CLAP space. Inference is serialised with
// audio embedding because the ONNX sessions are not safe for concurrent use.
func (a *Analyzer) EmbedText(ctx context.Context, prompt string) ([]float32, error) {
	// Prefer the dedicated text session; fall back to the combined handle when
	// only that one has the text tower loaded. Both pointers are read and used
	// under the same mutex Stop closes them with: a refresher must never enter
	// ONNX inference while shutdown is tearing the session down.
	a.textMu.Lock()
	if a.TextEmbedder != nil {
		defer a.textMu.Unlock()
		return a.TextEmbedder.EmbedText(prompt)
	}
	a.textMu.Unlock()

	a.embedMu.Lock()
	defer a.embedMu.Unlock()
	if a.Embedder == nil {
		return nil, dsp.ErrEmbeddingUnavailable
	}
	return a.Embedder.EmbedText(prompt)
}

// BackfillEmbeddings embeds analysed tracks that have no embedding for the
// current model. It runs inline (not through the job queue) because it is a
// single serialised producer anyway.
func (a *Analyzer) BackfillEmbeddings(ctx context.Context) (int, error) {
	a.embedMu.Lock()
	if a.Embedder == nil {
		a.embedMu.Unlock()
		return 0, nil
	}
	model := a.Embedder.Model()
	a.embedMu.Unlock()

	const batch = 128
	seen := make(map[string]struct{}, batch)
	total := 0

	for {
		refs, err := a.DB.TracksNeedingEmbeddings(ctx, model, batch)
		if err != nil {
			return total, err
		}
		added := 0
		for _, r := range refs {
			if _, ok := seen[r.ID]; ok {
				continue
			}
			seen[r.ID] = struct{}{}
			if err := ctx.Err(); err != nil {
				return total, err
			}
			before := a.embedded.Load()
			a.embedTrack(ctx, r.ID, r.Path)
			if a.embedded.Load() > before {
				total++
			}
			added++
		}
		if added == 0 {
			return total, nil
		}
	}
}

// Trigger starts a background catch-up: drop rows from an older DSP version,
// rebuild vectors (cheap), queue analysis, then embed whatever lacks an
// embedding.
func (a *Analyzer) Trigger(ctx context.Context) {
	if !a.Available() {
		return
	}
	// A scan completion, the periodic ticker and the boot call can coincide.
	// One catch-up at a time is enough; a second pass would only re-scan the
	// same rows.
	if !a.triggering.CompareAndSwap(false, true) {
		return
	}
	defer a.triggering.Store(false)

	if n, err := a.DB.InvalidateOutdatedAnalysis(ctx); err != nil {
		if !errors.Is(err, context.Canceled) {
			a.Log.Warn("invalidate outdated analysis", "err", err)
		}
	} else if n > 0 {
		a.Log.Info("re-queued tracks from an older analysis version", "count", n)
	}

	if n, err := a.BackfillVectors(ctx); err != nil {
		if !errors.Is(err, context.Canceled) {
			a.Log.Warn("vector backfill", "err", err)
		}
	} else if n > 0 {
		a.Log.Info("rebuilt track vectors", "count", n)
	}

	n, err := a.Backfill(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		a.Log.Warn("analysis backfill", "err", err)
	}
	if n > 0 {
		a.Log.Info("queued tracks for analysis", "count", n)
	}

	a.embedMu.Lock()
	emb := a.Embedder
	var model string
	if emb != nil {
		model = emb.Model()
	}
	a.embedMu.Unlock()
	if emb != nil {
		if dropped, err := a.DB.DeleteStaleEmbeddings(ctx, model); err != nil {
			a.Log.Warn("drop stale embeddings", "err", err)
		} else if dropped > 0 {
			a.Log.Info("dropped embeddings from a different model", "count", dropped)
		}
		if n, err := a.BackfillEmbeddings(ctx); err != nil && !errors.Is(err, context.Canceled) {
			a.Log.Warn("embedding backfill", "err", err)
		} else if n > 0 {
			a.Log.Info("embedded tracks", "count", n)
		}
	}
}

// Enqueue submits one track without blocking. A full queue drops the job; the
// backfill will find it later.
func (a *Analyzer) Enqueue(trackID, path string) {
	if !a.Available() || path == "" {
		return
	}
	select {
	case a.queue <- job{TrackID: trackID, Path: path}:
		a.queued.Add(1)
	default:
		// Dropped: remains "needing analysis".
	}
}

// Backfill queues every track that has no analysis row, in batches.
//
// Rows are only written when a worker finishes, so a naive "query until empty"
// loop re-enqueues the same tracks each pass. `seen` makes every pass strictly
// additive: the loop stops as soon as a batch introduces nothing new.
func (a *Analyzer) Backfill(ctx context.Context) (int, error) {
	const batch = 256
	total := 0
	seen := make(map[string]struct{}, batch)

	for {
		refs, err := a.DB.TracksNeedingAnalysis(ctx, batch)
		if err != nil {
			return total, err
		}

		added := 0
		for _, r := range refs {
			if _, ok := seen[r.ID]; ok {
				continue
			}
			seen[r.ID] = struct{}{}
			select {
			case a.queue <- job{TrackID: r.ID, Path: r.Path}:
				a.queued.Add(1)
				total++
				added++
			case <-ctx.Done():
				return total, ctx.Err()
			case <-a.stop:
				return total, nil
			}
		}
		if added == 0 {
			return total, nil
		}
	}
}

// Stats returns a progress snapshot, including the current DB backlog.
func (a *Analyzer) Stats(ctx context.Context) Stats {
	pending, _ := a.DB.CountTracksNeedingAnalysis(ctx)
	s := Stats{
		Queued:   a.queued.Load(),
		Analyzed: a.analyzed.Load(),
		Skipped:  a.skipped.Load(),
		Failed:   a.failed.Load(),
		Embedded: a.embedded.Load(),
		Pending:  pending,
		Running:  int(a.running.Load()),
	}
	if p := a.lastErr.Load(); p != nil {
		s.LastErrMsg = *p
	}
	return s
}

func (a *Analyzer) worker(ctx context.Context) {
	defer a.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.stop:
			return
		case j := <-a.queue:
			a.process(ctx, j)
		}
	}
}

func (a *Analyzer) process(ctx context.Context, j job) {
	a.running.Add(1)
	defer a.running.Add(-1)

	started := time.Now()
	features, err := a.Analyze(j.Path)
	if err != nil {
		if isUnsupported(err) {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(j.Path)), ".")
			marker := "unsupported"
			if ext != "" {
				marker += ":" + ext
			}
			if uerr := a.DB.UpsertAudioFeatures(context.WithoutCancel(ctx), db.AudioFeatures{
				TrackID:  j.TrackID,
				Analyzer: marker,
			}); uerr != nil {
				a.Log.Warn("record unsupported format", "track", j.TrackID, "err", uerr)
			}
			a.skipped.Add(1)
			a.Log.Debug("analysis skipped", "track", j.TrackID, "path", j.Path, "err", err)
			return
		}
		a.failed.Add(1)
		msg := err.Error()
		a.lastErr.Store(&msg)
		a.Log.Warn("analysis failed", "track", j.TrackID, "path", j.Path, "err", err)
		return
	}

	// A malformed-but-decodable file can yield zero duration. Retrying it
	// forever is worse than recording a permanent skip: the file will not get
	// more audio on the next boot.
	if features.DurationMS <= 0 {
		if uerr := a.DB.UpsertAudioFeatures(context.WithoutCancel(ctx), db.AudioFeatures{
			TrackID:  j.TrackID,
			Analyzer: "unsupported:no-duration",
		}); uerr != nil {
			a.Log.Warn("record zero-duration skip", "track", j.TrackID, "err", uerr)
		}
		a.skipped.Add(1)
		a.Log.Debug("analysis skipped: no duration", "track", j.TrackID, "path", j.Path)
		return
	}

	row := toRow(j.TrackID, features)
	writeCtx := context.WithoutCancel(ctx)
	if err := a.DB.UpsertAudioFeatures(writeCtx, row); err != nil {
		a.failed.Add(1)
		msg := err.Error()
		a.lastErr.Store(&msg)
		a.Log.Warn("persist analysis", "track", j.TrackID, "err", err)
		return
	}
	a.storeVector(writeCtx, j.TrackID, &row)
	a.embedTrack(writeCtx, j.TrackID, j.Path)
	a.analyzed.Add(1)
	a.Log.Debug("analyzed",
		"track", j.TrackID,
		"bpm", fmt.Sprintf("%.1f", features.BPM),
		"key", features.Camelot,
		"lufs", fmt.Sprintf("%.1f", features.LUFS),
		"ms", time.Since(started).Milliseconds(),
	)
}

func toRow(trackID string, f dsp.Features) db.AudioFeatures {
	row := db.AudioFeatures{
		TrackID:    trackID,
		MusicalKey: f.Camelot,
		Analyzer:   db.AnalyzerName,
	}
	if f.BPM > 0 {
		v := float64(f.BPM)
		row.BPM = &v
	}
	if f.BPMConfidence > 0 {
		v := float64(f.BPMConfidence)
		row.BPMConfidence = &v
	}
	if f.KeyIndex >= 0 {
		v := f.KeyIndex
		row.KeyIndex = &v
		minor := f.KeyIsMinor
		row.KeyIsMinor = &minor
	}
	if f.KeyConfidence > 0 {
		v := float64(f.KeyConfidence)
		row.KeyConfidence = &v
	}
	if f.LUFS > -70 {
		v := float64(f.LUFS)
		row.LUFSIntegrated = &v
	}
	if v := float64(f.DynamicRange); v > 0 {
		row.DynamicRange = &v
	}
	if v := float64(f.Energy); v > 0 {
		row.Energy = &v
	}
	if v := float64(f.Brightness); v > 0 {
		row.Brightness = &v
	}
	if v := float64(f.Acousticness); v > 0 {
		row.Acousticness = &v
	}
	if v := float64(f.VocalPresence); v > 0 {
		row.VocalPresence = &v
	}
	if v := float64(f.SpectralCentroid); v > 0 {
		row.SpectralCentroid = &v
	}
	if v := float64(f.SpectralRolloff); v > 0 {
		row.SpectralRolloff = &v
	}
	if v := float64(f.ZCR); v > 0 {
		row.ZCR = &v
	}
	if v := float64(f.Peak); v > 0 {
		row.Peak = &v
	}
	if len(f.BandShares) > 0 {
		shares := make([]float64, len(f.BandShares))
		for i, s := range f.BandShares {
			shares[i] = float64(s)
		}
		row.BandShares = shares
	}
	return row
}

func isUnsupported(err error) bool {
	return errors.Is(err, dsp.ErrUnsupported) || strings.Contains(err.Error(), "unsupported")
}
