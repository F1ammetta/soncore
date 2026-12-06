package scanner

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"soncore/internal/config"
	"soncore/internal/db"
)

// ErrAlreadyRunning is returned when a scan is requested while one is active.
var ErrAlreadyRunning = errors.New("scan already running")

// audioExts is the set of containers we index. Anything else is ignored.
var audioExts = map[string]bool{
	".flac": true, ".mp3": true, ".m4a": true, ".aac": true,
	".ogg": true, ".opus": true, ".wav": true, ".wv": true,
	".ape": true, ".aiff": true, ".aif": true, ".alac": true,
}

// skipDirs are never descended into.
var skipDirs = map[string]bool{
	"@eaDir": true, ".git": true, "#recycle": true, "lost+found": true,
	".stfolder": true, ".Trash-1000": true,
}

// Scanner walks the library and keeps SQLite in sync.
//
// The fast pass compares (path, mtime, size) and skips unchanged files
// entirely; only new/changed files are parsed, and parsing runs on a bounded
// worker pool so streaming never stutters.
type Scanner struct {
	DB  *db.DB
	Cfg *config.Config
	Log *slog.Logger

	// OnIndexed, when set, is called after a track row is written. It must not
	// block: the analyzer implementation enqueues and returns immediately.
	OnIndexed func(trackID, path string)
	// OnScanDone runs after a scan (including pruning), so the analyzer can
	// pick up whatever the lossy queue dropped.
	OnScanDone func(context.Context)

	base    context.Context
	running atomic.Bool
}

// New constructs a scanner.
func New(database *db.DB, cfg *config.Config, log *slog.Logger) *Scanner {
	return &Scanner{DB: database, Cfg: cfg, Log: log}
}

// Stats summarizes a scan.
type Stats struct {
	Files     int
	Unchanged int
	Indexed   int
	Failed    int
	Removed   int
	Duration  time.Duration
}

type fileEntry struct {
	Path  string
	Size  int64
	MTime int64
}

// Start launches the initial scan and the periodic rescan loop.
func (s *Scanner) Start(ctx context.Context) {
	s.base = ctx
	if s.Cfg.ScanOnStart {
		go s.trigger(ctx)
	}
	if s.Cfg.ScanInterval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(s.Cfg.ScanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.trigger(ctx)
			}
		}
	}()
}

// Trigger asks for a scan without blocking. Concurrent requests are dropped.
// It runs under the server's lifetime context so shutdown can cancel a scan
// started from an API handler.
func (s *Scanner) Trigger() {
	parent := s.base
	if parent == nil {
		parent = context.Background()
	}
	// Flip the flag before returning so a getScanStatus immediately after
	// startScan reports scanning=true. Scan sets it again once it owns the
	// running flag, which is harmless.
	if !s.running.Load() {
		_ = s.DB.SetScanRunning(context.WithoutCancel(parent), true)
	}
	go s.trigger(parent)
}

func (s *Scanner) trigger(parent context.Context) {
	if s.running.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Hour)
	defer cancel()
	if _, err := s.Scan(ctx); err != nil && !errors.Is(err, ErrAlreadyRunning) {
		s.Log.Error("scan failed", "err", err)
		_ = s.DB.SetScanError(context.WithoutCancel(ctx), err.Error())
	}
}

// Scan performs one full pass. It is safe to call concurrently: extra calls
// return ErrAlreadyRunning immediately.
func (s *Scanner) Scan(ctx context.Context) (Stats, error) {
	var stats Stats
	if !s.running.CompareAndSwap(false, true) {
		return stats, ErrAlreadyRunning
	}
	defer s.running.Store(false)

	started := time.Now()
	if err := s.DB.SetScanRunning(ctx, true); err != nil {
		return stats, err
	}
	defer func() {
		_ = s.DB.SetScanRunning(context.WithoutCancel(ctx), false)
	}()

	files, err := s.collect(ctx)
	if err != nil {
		return stats, err
	}
	stats.Files = len(files)

	// Destructive-scan guard: an unmounted NFS/USB root (or an unreadable
	// subtree) yields few or zero files. Pruning against that would delete the
	// library and its listening history irreversibly. Require an explicit
	// opt-in for a mass deletion.
	if !s.Cfg.AllowMassDelete {
		existing, err := s.DB.CountTracks(ctx)
		if err != nil {
			return stats, err
		}
		if existing > 0 && len(files) == 0 {
			return stats, errors.New("refusing to prune: music root yielded no files (set SONCORE_ALLOW_MASS_DELETE=true to override)")
		}
		if existing > 0 && len(files) < existing/5 {
			return stats, fmt.Errorf("refusing to prune %d of %d tracks (set SONCORE_ALLOW_MASS_DELETE=true to override)",
				existing-len(files), existing)
		}
	}

	// Fast path: unchanged files never leave the main goroutine.
	seen := make(map[string]struct{}, len(files))
	var todo []fileEntry
	for _, f := range files {
		seen[f.Path] = struct{}{}
		_, mtime, size, err := s.DB.ExistingTrack(ctx, f.Path)
		if err == nil && mtime == f.MTime && size == f.Size {
			stats.Unchanged++
			continue
		}
		todo = append(todo, f)
	}

	s.Log.Info("scan started", "files", len(files), "changed", len(todo))
	_ = s.DB.UpdateScanProgress(ctx, int64(stats.Unchanged), "")

	workers := s.Cfg.ScanWorkers
	if workers < 1 {
		workers = 1
	}
	if workers > runtime.NumCPU() {
		workers = runtime.NumCPU()
	}

	jobs := make(chan fileEntry, workers*2)
	results := make(chan parsedTrack, workers*2)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for entry := range jobs {
				parsed, err := s.parseFile(ctx, entry)
				if err != nil {
					s.Log.Debug("parse failed", "path", entry.Path, "err", err)
					select {
					case results <- parsedTrack{err: err}:
					case <-ctx.Done():
						return
					}
					continue
				}
				select {
				case results <- parsed:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, f := range todo {
			select {
			case jobs <- f:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	// Single writer: SQLite stays happy and artist/album upserts are deduped.
	knownArtists := map[string]string{}
	knownAlbums := map[string]string{}
	processed := 0

	for res := range results {
		processed++
		if res.err != nil {
			stats.Failed++
			continue
		}

		if _, ok := knownArtists[res.ArtistID]; !ok {
			if err := s.DB.UpsertArtist(ctx, res.ArtistID, res.ArtistName, res.ArtistSort); err != nil {
				s.Log.Warn("upsert artist", "name", res.ArtistName, "err", err)
			} else {
				knownArtists[res.ArtistID] = res.ArtistName
			}
		}
		if res.AlbumArtistID != "" && res.AlbumArtistID != res.ArtistID {
			if _, ok := knownArtists[res.AlbumArtistID]; !ok {
				if err := s.DB.UpsertArtist(ctx, res.AlbumArtistID, res.AlbumArtist, res.AlbumArtist); err != nil {
					s.Log.Warn("upsert album artist", "name", res.AlbumArtist, "err", err)
				} else {
					knownArtists[res.AlbumArtistID] = res.AlbumArtist
				}
			}
		}
		if _, ok := knownAlbums[res.AlbumID]; !ok {
			if err := s.DB.UpsertAlbum(ctx, res.AlbumID, res.AlbumArtistID, res.AlbumName, res.AlbumSort,
				res.Year, res.Genre, ""); err != nil {
				s.Log.Warn("upsert album", "name", res.AlbumName, "err", err)
			} else {
				knownAlbums[res.AlbumID] = res.AlbumName
			}
		}
		if err := s.DB.UpsertTrack(ctx, res.Track); err != nil {
			s.Log.Warn("upsert track", "path", res.Track.FilePath, "err", err)
			stats.Failed++
			continue
		}
		stats.Indexed++
		if s.OnIndexed != nil {
			s.OnIndexed(res.Track.ID, res.Track.FilePath)
		}

		if processed%25 == 0 {
			_ = s.DB.UpdateScanProgress(context.WithoutCancel(ctx), int64(stats.Unchanged+processed), res.Track.FilePath)
		}
	}

	// Remove rows whose files disappeared.
	all, err := s.DB.AllTrackFiles(ctx)
	if err == nil {
		for _, t := range all {
			if _, ok := seen[t.Path]; !ok {
				if err := s.DB.DeleteTrack(ctx, t.ID); err == nil {
					stats.Removed++
				}
			}
		}
		if stats.Removed > 0 {
			_ = s.DB.PruneAlbumsAndArtists(ctx)
		}
	}

	stats.Duration = time.Since(started)
	_ = s.DB.UpdateScanProgress(context.WithoutCancel(ctx), int64(stats.Files), "")
	s.Log.Info("scan finished",
		"files", stats.Files,
		"unchanged", stats.Unchanged,
		"indexed", stats.Indexed,
		"failed", stats.Failed,
		"removed", stats.Removed,
		"duration", stats.Duration.Round(time.Millisecond),
	)
	if s.OnScanDone != nil {
		s.OnScanDone(context.WithoutCancel(ctx))
	}
	return stats, nil
}

// collect walks the music root and returns indexable files.
func (s *Scanner) collect(ctx context.Context) ([]fileEntry, error) {
	var files []fileEntry
	err := filepath.WalkDir(s.Cfg.MusicDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if path != s.Cfg.MusicDir && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !audioExts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files = append(files, fileEntry{
			Path: path,
			Size: info.Size(),
			// Nanosecond precision: a replaced file with the same size and a
			// preserved second-granularity mtime (rsync -t, some restores)
			// otherwise keeps stale features and embeddings.
			MTime: info.ModTime().UnixNano(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk music dir: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// relPath returns a stable path relative to the music root for ID derivation.
func (s *Scanner) relPath(path string) string {
	rel, err := filepath.Rel(s.Cfg.MusicDir, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// stableID derives a deterministic, client-safe id: a one-letter kind prefix
// plus the hex of a UUIDv5 of key. The hyphens of a UUID are dropped because
// Linux clients embed ids in D-Bus object paths, where they are illegal (see
// db.NewID), and a leading digit is equally illegal, hence the prefix.
func stableID(prefix, key string) string {
	sum := uuid.NewSHA1(uuid.NameSpaceURL, []byte(key))
	return prefix + hex.EncodeToString(sum[:])
}

// artistID derives a deterministic id from a lower-cased artist name.
func artistID(name string) string {
	return stableID("r", "soncore:artist:"+strings.ToLower(strings.TrimSpace(name)))
}

// albumID derives a deterministic id from (album artist, album).
func albumID(albumArtist, album string) string {
	key := strings.ToLower(strings.TrimSpace(albumArtist)) + "\x00" + strings.ToLower(strings.TrimSpace(album))
	return stableID("a", "soncore:album:"+key)
}

// trackID derives a deterministic id from the library-relative path.
func (s *Scanner) trackID(path string) string {
	return stableID("t", "soncore:track:"+s.relPath(path))
}
