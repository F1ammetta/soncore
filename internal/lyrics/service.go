package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"soncore/internal/db"
)

// Lyric sources, stored in track_lyrics.source.
const (
	SourceEmbedded = "embedded"
	SourceSidecar  = "sidecar"
	SourceLRCLIB   = "lrclib"
	SourceNetEase  = "netease"
	SourceQQ       = "qq"
	// SourceNegative marks a cached "nothing found" row.
	SourceNegative = "negative"
)

// Query is the metadata a provider needs to look a track up.
type Query struct {
	Artist     string
	Title      string
	Album      string
	DurationMS int64
}

// Result is one resolved lyrics document.
type Result struct {
	Source   string `json:"source"`
	Language string `json:"language,omitempty"`
	Synced   bool   `json:"synced"`
	Lines    []Line `json:"lines,omitempty"`
	Plain    string `json:"plain,omitempty"`
}

// Provider is one external lyrics backend.
type Provider interface {
	Name() string
	Fetch(ctx context.Context, client *http.Client, q Query) (*Result, error)
}

// Service resolves lyrics for a track, in order:
//
//	embedded tag -> .lrc sidecar -> cached row -> providers
//
// Provider failures and empty answers are cached as a negative row so a track
// is not looked up again for NegativeTTL.
type Service struct {
	DB          *db.DB
	Log         *slog.Logger
	Providers   []Provider
	Client      *http.Client
	NegativeTTL time.Duration
	Now         func() time.Time

	mu       sync.Mutex
	inflight map[string]*call
}

type call struct {
	done chan struct{}
	res  *Result
	err  error
}

// NewService builds the waterfall. Providers may be empty (local sources only).
func NewService(database *db.DB, log *slog.Logger, client *http.Client, providers []Provider, negativeTTL time.Duration) *Service {
	if log == nil {
		log = slog.Default()
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if negativeTTL <= 0 {
		negativeTTL = 14 * 24 * time.Hour
	}
	return &Service{
		DB:          database,
		Log:         log,
		Providers:   providers,
		Client:      client,
		NegativeTTL: negativeTTL,
		inflight:    make(map[string]*call),
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Get resolves lyrics for a track. It returns ErrNotFound when no source has
// them (including while a negative cache entry is fresh).
func (s *Service) Get(ctx context.Context, track *db.Track) (*Result, error) {
	// Local sources are cheap and always authoritative.
	if r, err := s.local(track); err == nil {
		return r, nil
	} else if !errors.Is(err, ErrNotFound) {
		s.Log.Debug("local lyrics", "track", track.ID, "err", err)
	}

	now := s.now().Unix()
	if st, err := s.DB.GetStoredLyrics(ctx, track.ID); err == nil {
		if st.NegativeUntil > now {
			return nil, ErrNotFound
		}
		if r, derr := decodeStored(st); derr == nil {
			return r, nil
		}
	}

	if len(s.Providers) == 0 {
		return nil, ErrNotFound
	}
	return s.fetch(ctx, track)
}

// local tries the embedded tag and the .lrc sidecar.
func (s *Service) local(track *db.Track) (*Result, error) {
	if track.FilePath == "" {
		return nil, ErrNotFound
	}
	if lines, plain, synced, err := EmbeddedLyrics(track.FilePath); err == nil {
		return normalize(&Result{
			Source: SourceEmbedded,
			Synced: synced,
			Lines:  lines,
			Plain:  plain,
		}), nil
	}
	if lines, plain, synced, err := LoadSidecar(track.FilePath); err == nil {
		return normalize(&Result{
			Source: SourceSidecar,
			Synced: synced,
			Lines:  lines,
			Plain:  plain,
		}), nil
	}
	return nil, ErrNotFound
}

// fetch coalesces concurrent lookups for the same track and runs the
// provider waterfall.
func (s *Service) fetch(ctx context.Context, track *db.Track) (*Result, error) {
	key := track.ID

	s.mu.Lock()
	if c, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.res, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()

	c.res, c.err = s.resolve(ctx, track)
	close(c.done)
	s.mu.Lock()
	delete(s.inflight, key)
	s.mu.Unlock()
	return c.res, c.err
}

func (s *Service) resolve(ctx context.Context, track *db.Track) (*Result, error) {
	q := Query{
		Artist:     track.ArtistName,
		Title:      track.Title,
		Album:      track.AlbumName,
		DurationMS: track.DurationMS,
	}

	for _, p := range s.Providers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Each provider gets its own short budget: one slow backend must not
		// consume the whole request.
		pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		res, err := p.Fetch(pctx, s.Client, q)
		cancel()

		switch {
		case err == nil && hasContent(res):
			res.Source = p.Name()
			normalize(res)
			s.persist(ctx, track.ID, res)
			return res, nil
		case err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, context.Canceled):
			s.Log.Debug("lyrics provider failed", "provider", p.Name(), "track", track.ID, "err", err)
		}
	}

	// Cache the miss so we do not hammer providers every play.
	now := s.now()
	_ = s.DB.UpsertStoredLyrics(ctx, db.StoredLyrics{
		TrackID:       track.ID,
		Source:        SourceNegative,
		FetchedAt:     now.Unix(),
		NegativeUntil: now.Add(s.NegativeTTL).Unix(),
	})
	return nil, ErrNotFound
}

func hasContent(r *Result) bool {
	if r == nil {
		return false
	}
	return len(r.Lines) > 0 || strings.TrimSpace(r.Plain) != ""
}

func (s *Service) persist(ctx context.Context, trackID string, res *Result) {
	encoded, err := json.Marshal(res)
	if err != nil {
		s.Log.Debug("marshal lyrics", "track", trackID, "err", err)
		return
	}
	if err := s.DB.UpsertStoredLyrics(ctx, db.StoredLyrics{
		TrackID:        trackID,
		Source:         res.Source,
		Language:       res.Language,
		Synced:         res.Synced,
		StructuredJSON: string(encoded),
		PlainText:      res.Plain,
		FetchedAt:      s.now().Unix(),
	}); err != nil {
		s.Log.Debug("persist lyrics", "track", trackID, "err", err)
	}
}

func decodeStored(st *db.StoredLyrics) (*Result, error) {
	if st.Source == SourceNegative || (st.StructuredJSON == "" && st.PlainText == "") {
		return nil, ErrNotFound
	}
	var r Result
	if st.StructuredJSON != "" {
		if err := json.Unmarshal([]byte(st.StructuredJSON), &r); err != nil {
			return nil, ErrNotFound
		}
	}
	if r.Source == "" {
		r.Source = st.Source
	}
	if r.Language == "" {
		r.Language = st.Language
	}
	r.Synced = r.Synced || st.Synced
	if r.Plain == "" {
		r.Plain = st.PlainText
	}
	if !hasContent(&r) {
		return nil, ErrNotFound
	}
	return normalize(&r), nil
}

// SidecarOnly reports whether network lookup is disabled.
func (s *Service) SidecarOnly() bool { return len(s.Providers) == 0 }
