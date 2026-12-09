package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"soncore/internal/db"
	"soncore/internal/history"
)

// runImport dispatches `soncore import …`.
func runImport(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf(`usage: soncore import lastfm --file EXPORT.csv --user NAME [--data DIR] [--dry-run]`)
	}
	switch args[0] {
	case "lastfm":
		return importLastFM(ctx, args[1:])
	default:
		return fmt.Errorf("unknown import source %q (only \"lastfm\")", args[0])
	}
}

// importLastFM loads a Last.fm export into playback_events.
//
// This is a maintenance command, not a server feature: it runs against the
// database file, prints what it did, and exits. The server may keep running —
// SQLite is in WAL mode and the import is a single short transaction — but the
// generated playlists are only rebuilt on the next scheduler cycle unless the
// user refreshes them from the web UI.
func importLastFM(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("import lastfm", flag.ContinueOnError)
	var (
		file    = fs.String("file", "", "Last.fm CSV export to read (required)")
		user    = fs.String("user", "", "username the plays belong to (required)")
		data    = fs.String("data", envOr("SONCORE_DATA_DIR", "./data"), "Soncore data directory holding soncore.db")
		window  = fs.Duration("window", time.Minute, "a play this close to an existing play of the same track is the same listen")
		dryRun  = fs.Bool("dry-run", false, "match and report without writing")
		replace = fs.Bool("replace", false, "drop this user's previously imported history first")
		undo    = fs.Bool("undo", false, "drop this user's imported history and stop")
	)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("--file is required")
	}
	if *user == "" {
		return fmt.Errorf("--user is required")
	}

	dbPath := dbPathFor(*data)
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("open database %s: %w", dbPath, err)
	}

	if *undo {
		return undoImport(ctx, dbPath, *user)
	}

	f, err := os.Open(*file)
	if err != nil {
		return err
	}
	defer f.Close()

	plays, skipped, err := history.ParseLastFM(f)
	if err != nil {
		return fmt.Errorf("parse %s: %w", *file, err)
	}
	if len(plays) == 0 {
		return fmt.Errorf("%s: no plays found", *file)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()

	account, err := database.FindUserByUsername(ctx, *user)
	if err != nil {
		return fmt.Errorf("user %q: %w", *user, err)
	}
	tracks, err := database.LibraryTracks(ctx)
	if err != nil {
		return err
	}

	cands := make([]history.Candidate, 0, len(tracks))
	for _, t := range tracks {
		cands = append(cands, history.Candidate{
			TrackID: t.ID,
			Title:   t.Title,
			Artist:  t.ArtistName,
			Album:   t.AlbumName,
		})
	}
	matcher := history.NewMatcher(cands)

	var (
		events       []db.HistoryEvent
		matched      int
		aliasMatched int
		titleOnly    int
		exactTracks  = make(map[string]bool)
		missed       = make(map[string]int)
		first        = plays[0].StartedAt
		last         = plays[0].StartedAt
		want         = make(map[string]bool, len(plays))
	)
	for _, p := range plays {
		want[p.Artist+"\x00"+p.Title] = true
		if p.StartedAt < first {
			first = p.StartedAt
		}
		if p.StartedAt > last {
			last = p.StartedAt
		}
		c, conf := matcher.Match(p)
		if conf == history.NoMatch {
			missed[p.Artist]++
			if matcher.TitleMatches(p.Title) {
				titleOnly++
			}
			continue
		}
		matched++
		if conf == history.AliasMatch {
			aliasMatched++
		}
		exactTracks[c.TrackID] = true
		events = append(events, db.HistoryEvent{TrackID: c.TrackID, StartedAt: p.StartedAt})
	}

	fmt.Printf("%s\n", *file)
	fmt.Printf("  plays            %d (%d distinct songs), %s → %s\n",
		len(plays), len(want), day(first), day(last))
	if skipped > 0 {
		fmt.Printf("  unusable rows    %d\n", skipped)
	}
	fmt.Printf("  library          %d tracks, %d matched\n", len(tracks), len(exactTracks))
	fmt.Printf("  matched          %d plays (%.1f%%), %d via a collaborator credit\n",
		matched, percent(matched, len(plays)), aliasMatched)
	fmt.Printf("  not in library   %d plays (%.1f%%), %d with a matching title but another artist\n",
		len(plays)-matched, percent(len(plays)-matched, len(plays)), titleOnly)

	if len(missed) > 0 {
		fmt.Println("  top unmatched artists:")
		for _, e := range topCounts(missed, 10) {
			fmt.Printf("    %5d  %s\n", e.n, e.name)
		}
	}

	if *dryRun {
		fmt.Printf("  dry run          nothing written\n")
		return nil
	}

	if *replace {
		removed, err := database.ClearImportedHistory(ctx, account.ID)
		if err != nil {
			return err
		}
		fmt.Printf("  replaced         %d previously imported plays\n", removed)
	}

	inserted, existing, err := database.ImportPlaybackEvents(ctx, account.ID, events, int64(window.Seconds()))
	if err != nil {
		return err
	}
	fmt.Printf("  imported         %d plays for %s\n", inserted, account.Username)
	if existing > 0 {
		fmt.Printf("  already recorded %d plays (same track within %s, or a previous import)\n",
			existing, window.String())
	}
	fmt.Println("  next step        refresh the user's playlists from the web UI,")
	fmt.Println("                   or let the daily recommendation cycle pick it up")
	return nil
}

// undoImport removes the history a previous import added and reports the count.
// It is the escape hatch for an experiment: the algorithm effect of an import is
// only visible in the generated playlists, and this puts the account back to the
// plays the server itself recorded.
func undoImport(ctx context.Context, dbPath, username string) error {
	database, err := db.Open(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()
	account, err := database.FindUserByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("user %q: %w", username, err)
	}
	removed, err := database.ClearImportedHistory(ctx, account.ID)
	if err != nil {
		return err
	}
	fmt.Printf("removed %d imported plays for %s (server-recorded plays are untouched)\n",
		removed, account.Username)
	return nil
}

func dbPathFor(dir string) string {
	return dir + string(os.PathSeparator) + "soncore.db"
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func percent(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(part) / float64(total)
}

func day(unix int64) string {
	return time.Unix(unix, 0).UTC().Format("2006-01-02")
}

type count struct {
	name string
	n    int
}

func topCounts(m map[string]int, n int) []count {
	out := make([]count, 0, len(m))
	for k, v := range m {
		out = append(out, count{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].name < out[j].name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
