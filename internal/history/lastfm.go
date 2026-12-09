// Package history imports external listening history into Soncore.
//
// Soncore only knows the plays it served itself. A Last.fm export also covers
// listening that happened elsewhere (Spotify, Navidrome, a previous server),
// which is exactly the evidence the recommenders want: per-track play counts,
// last-played times and session co-occurrence. This package parses such an
// export and resolves each row to a library track; the write path lives in
// db.ImportPlaybackEvents.
package history

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Play is one row from an external listening-history export.
type Play struct {
	// StartedAt is when the track started, in Unix seconds UTC.
	StartedAt int64
	Artist    string
	Title     string
	Album     string
}

// lastFMColumns is the column order of Last.fm's "recent tracks" export:
// uts,utc_time,artist,artist_mbid,album,album_mbid,track,track_mbid.
// The header is read when present so a reordered or extended export still
// parses; this is the fallback for a headerless file.
var lastFMColumns = map[string]int{"uts": 0, "artist": 2, "album": 4, "track": 6}

const bom = "\ufeff"

// ParseLastFM reads a Last.fm "recent tracks" CSV export.
//
// Rows without a usable timestamp, artist or title are counted in skipped
// rather than aborting the import. A two-year export usually carries a few
// truncated or blank lines, and losing the whole file over them helps nobody;
// a malformed header or an unreadable stream is still an error.
func ParseLastFM(r io.Reader) (plays []Play, skipped int, err error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	cols := lastFMColumns
	first := true
	for {
		rec, rerr := cr.Read()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			// A single bad record is recoverable; anything else is not. The
			// reader resumes on the next line after a parse error.
			var parseErr *csv.ParseError
			if errors.As(rerr, &parseErr) {
				skipped++
				continue
			}
			return nil, skipped, fmt.Errorf("read csv: %w", rerr)
		}
		if first {
			first = false
			if len(rec) > 0 {
				rec[0] = strings.TrimPrefix(rec[0], bom)
			}
			if header, ok := headerColumns(rec); ok {
				cols = header
				continue
			}
		}
		p, ok := parseRow(rec, cols)
		if !ok {
			skipped++
			continue
		}
		plays = append(plays, p)
	}
	return plays, skipped, nil
}

// headerColumns recognises a header row and returns its column index. It
// requires the two columns an import cannot work without.
func headerColumns(rec []string) (map[string]int, bool) {
	idx := make(map[string]int, len(rec))
	for i, cell := range rec {
		idx[strings.ToLower(strings.TrimSpace(cell))] = i
	}
	if _, ok := idx["uts"]; !ok {
		return nil, false
	}
	if _, ok := idx["track"]; !ok {
		return nil, false
	}
	if _, ok := idx["artist"]; !ok {
		return nil, false
	}
	return idx, true
}

func parseRow(rec []string, cols map[string]int) (Play, bool) {
	raw := field(rec, cols, "uts")
	uts, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || uts <= 0 {
		return Play{}, false
	}
	p := Play{
		StartedAt: uts,
		Artist:    strings.TrimSpace(field(rec, cols, "artist")),
		Title:     strings.TrimSpace(field(rec, cols, "track")),
		Album:     strings.TrimSpace(field(rec, cols, "album")),
	}
	if p.Artist == "" || p.Title == "" {
		return Play{}, false
	}
	return p, true
}

func field(rec []string, cols map[string]int, name string) string {
	i, ok := cols[name]
	if !ok || i < 0 || i >= len(rec) {
		return ""
	}
	return rec[i]
}
