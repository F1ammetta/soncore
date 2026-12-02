package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// LRCLIB is the primary provider: a free, documented, no-auth lyrics API with
// genuinely synced output.
//
// https://lrclib.net/docs
type LRCLIB struct {
	// BaseURL is overridable for tests.
	BaseURL string
	// UserAgent identifies Soncore as required by LRCLIB's etiquette.
	UserAgent string
}

// NewLRCLIB returns the default LRCLIB provider.
func NewLRCLIB() *LRCLIB {
	return &LRCLIB{
		BaseURL:   "https://lrclib.net",
		UserAgent: "Soncore/0.1 (https://github.com/F1ammetta/soncore)",
	}
}

func (l *LRCLIB) Name() string { return SourceLRCLIB }

type lrclibRecord struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
	Instrumental bool    `json:"instrumental"`
}

func (l *LRCLIB) Fetch(ctx context.Context, client *http.Client, q Query) (*Result, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, ErrNotFound
	}

	base := strings.TrimSuffix(l.BaseURL, "/")
	if base == "" {
		base = "https://lrclib.net"
	}

	var lastErr error = ErrNotFound
	for _, title := range titleVariants(q.Title) {
		attempt := q
		attempt.Title = title
		res, err := l.fetchOne(ctx, client, base, attempt)
		if err == nil {
			return res, nil
		}
		if !errors.Is(err, ErrNotFound) {
			lastErr = err
		}
	}
	return nil, lastErr
}

// fetchOne tries the exact endpoint, then search, for a single title variant.
func (l *LRCLIB) fetchOne(ctx context.Context, client *http.Client, base string, q Query) (*Result, error) {
	// Exact lookup first: it matches on duration and avoids wrong versions.
	params := url.Values{}
	params.Set("track_name", q.Title)
	if q.Artist != "" {
		params.Set("artist_name", q.Artist)
	}
	if q.Album != "" {
		params.Set("album_name", q.Album)
	}
	if q.DurationMS > 0 {
		params.Set("duration", strconv.FormatInt(q.DurationMS/1000, 10))
	}

	rec, err := l.get(ctx, client, base+"/api/get?"+params.Encode())
	if err == nil && rec != nil {
		return rec.toResult(), nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	// Fall back to search and take the best title/artist match.
	search := url.Values{}
	search.Set("track_name", q.Title)
	if q.Artist != "" {
		search.Set("artist_name", q.Artist)
	}
	records, err := l.search(ctx, client, base+"/api/search?"+search.Encode())
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, ErrNotFound
	}

	best := records[0]
	bestScore := -1
	for _, r := range records {
		if strings.TrimSpace(r.SyncedLyrics) == "" && strings.TrimSpace(r.PlainLyrics) == "" {
			continue
		}
		// A record for a live/remastered/cover version aligns at the start and
		// drifts through the song; only accept a close duration.
		if q.DurationMS > 0 && r.Duration > 0 {
			diff := int64(r.Duration*1000) - q.DurationMS
			if diff < 0 {
				diff = -diff
			}
			if diff > durationTolerance {
				continue
			}
		}
		score := 0
		if strings.EqualFold(strings.TrimSpace(r.TrackName), strings.TrimSpace(q.Title)) {
			score += 2
		}
		if q.Artist != "" && strings.Contains(strings.ToLower(r.ArtistName), strings.ToLower(q.Artist)) {
			score++
		}
		if r.SyncedLyrics != "" {
			score += 2
		}
		if score > bestScore {
			best, bestScore = r, score
		}
	}
	if bestScore < 0 {
		return nil, ErrNotFound
	}
	if best.SyncedLyrics == "" && best.PlainLyrics == "" {
		return nil, ErrNotFound
	}
	return best.toResult(), nil
}

func (r lrclibRecord) toResult() *Result {
	if r.Instrumental {
		return &Result{Source: SourceLRCLIB, Plain: ""}
	}
	out := &Result{Source: SourceLRCLIB}
	if lines, offset := ParseLRCWithOffset(r.SyncedLyrics); len(lines) > 0 {
		out.Lines = lines
		out.Synced = true
		out.OffsetMS = offset
		out.Plain = plainFrom(lines)
		return out
	}
	out.Plain = strings.TrimSpace(r.PlainLyrics)
	return out
}

func (l *LRCLIB) get(ctx context.Context, client *http.Client, endpoint string) (*lrclibRecord, error) {
	var rec lrclibRecord
	if err := l.fetchJSON(ctx, client, endpoint, &rec); err != nil {
		return nil, err
	}
	if rec.SyncedLyrics == "" && rec.PlainLyrics == "" && !rec.Instrumental {
		return nil, ErrNotFound
	}
	return &rec, nil
}

func (l *LRCLIB) search(ctx context.Context, client *http.Client, endpoint string) ([]lrclibRecord, error) {
	var records []lrclibRecord
	if err := l.fetchJSON(ctx, client, endpoint, &records); err != nil {
		return nil, err
	}
	return records, nil
}

func (l *LRCLIB) fetchJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if l.UserAgent != "" {
		req.Header.Set("User-Agent", l.UserAgent)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("lrclib: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("lrclib: decode: %w", err)
	}
	return nil
}
