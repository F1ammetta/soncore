package recommend

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"soncore/internal/db"
)

func openDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "rec.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func vec(primary int, tail int, amount float32) []float32 {
	v := make([]float32, db.EmbeddingDim)
	v[primary] = 1
	if tail >= 0 {
		v[tail] = amount
	}
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	n = sqrt(n)
	for i := range v {
		v[i] = float32(float64(v[i]) / n)
	}
	return v
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	x := v
	for i := 0; i < 40; i++ {
		x = 0.5 * (x + v/x)
	}
	return x
}

func f(v float64) *float64 { return &v }

// seed builds two clearly separated clusters with genres and features.
func seed(t *testing.T, d *db.DB) {
	t.Helper()
	ctx := context.Background()

	if err := d.CreateUser(ctx, db.User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ id, name string }{
		{"a-folk", "Folk Artist"}, {"a-metal", "Metal Artist"},
	} {
		if err := d.UpsertArtist(ctx, a.id, a.name, a.name); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAlbum(ctx, "al-"+a.id, a.id, "Album "+a.name, "Album "+a.name, 2024, "", ""); err != nil {
			t.Fatal(err)
		}
	}

	add := func(id, artist, genre string, vec []float32, bpm float64) {
		if err := d.UpsertTrack(ctx, db.Track{
			ID: id, ArtistID: artist, AlbumID: "al-" + artist,
			Title: id, SortTitle: id, TrackNumber: 1, DiscNumber: 1,
			Genre: genre, DurationMS: 180_000, Bitrate: 900, SampleRate: 44_100,
			Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: "/music/" + id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAudioFeatures(ctx, db.AudioFeatures{
			TrackID: id, BPM: f(bpm), Energy: f(0.5), Brightness: f(0.5),
			MusicalKey: "8A", Analyzer: db.AnalyzerName,
		}); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertTrackEmbedding(ctx, id, "test", vec); err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 8; i++ {
		add("folk-"+string(rune('a'+i)), "a-folk", "Folk", vec(0, 1, float32(i)/40), 90)
		add("metal-"+string(rune('a'+i)), "a-metal", "Metal", vec(300, 301, float32(i)/40), 170)
	}
}

func TestGenerateClustersAreNamedAndSeparated(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	got, err := Generate(context.Background(), d, Options{UserID: "u1", Clusters: 2, Size: 6})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 2 {
		t.Fatalf("generated %d playlists", len(got))
	}

	names := map[string]bool{}
	for _, g := range got {
		if g.Kind != "cluster" {
			continue
		}
		if !strings.HasPrefix(g.Name, "For You · ") {
			t.Errorf("cluster name = %q", g.Name)
		}
		names[g.Name] = true
		// A cluster playlist must be single-genre-ish: ours are pure by design.
		families := map[string]int{}
		for _, id := range g.TrackIDs {
			switch {
			case strings.HasPrefix(id, "folk-"):
				families["folk"]++
			case strings.HasPrefix(id, "metal-"):
				families["metal"]++
			}
		}
		if families["folk"] > 0 && families["metal"] > 0 {
			t.Errorf("cluster %s mixed both families: %v", g.Name, families)
		}
		if len(g.TrackIDs) == 0 || len(g.TrackIDs) > 6 {
			t.Errorf("cluster %s has %d tracks", g.Name, len(g.TrackIDs))
		}
	}
	if len(names) != 2 {
		t.Errorf("expected two distinct cluster names, got %v", names)
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	opt := Options{UserID: "u1", Clusters: 2, Size: 5}
	a, err := Generate(context.Background(), d, opt)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate(context.Background(), d, opt)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != len(b) {
		t.Fatalf("different lengths: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Name != b[i].Name || strings.Join(a[i].TrackIDs, ",") != strings.Join(b[i].TrackIDs, ",") {
			t.Fatalf("playlist %d differs between runs", i)
		}
	}
}

func TestRediscoverAndFresh(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	// Five loved, long-forgotten tracks; folk-a is the oldest so it must lead.
	base := time.Now().Add(-90 * 24 * time.Hour).Unix()
	for i, id := range []string{"folk-a", "folk-b", "folk-c", "folk-d", "folk-e"} {
		if _, err := d.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'u1', ?, ?, 180000, 180000, 1.0, 0, 'x', 1)`,
			"e"+id, id, base+int64(i)*3600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5})
	if err != nil {
		t.Fatal(err)
	}

	var rediscover, fresh *Generated
	for i := range got {
		switch got[i].Kind {
		case "rediscover":
			rediscover = &got[i]
		case "fresh":
			fresh = &got[i]
		}
	}
	if rediscover == nil {
		t.Fatal("no Rediscover playlist")
	}
	if rediscover.TrackIDs[0] != "folk-a" {
		t.Errorf("Rediscover starts with %s, want the oldest forgotten track", rediscover.TrackIDs[0])
	}
	if fresh == nil {
		t.Fatal("no Fresh Finds playlist")
	}
	played := map[string]bool{"folk-a": true, "folk-b": true, "folk-c": true, "folk-d": true, "folk-e": true}
	for _, id := range fresh.TrackIDs {
		if played[id] {
			t.Errorf("Fresh Finds contains an already-played track: %s", id)
		}
	}
}

func TestRefreshPersistsAndReusesPlaylists(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	n, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5, RefreshIntervalMins: 60})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("nothing generated")
	}

	first, err := d.ListRecommendations(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != n {
		t.Fatalf("rows = %d, want %d", len(first), n)
	}

	// Regenerating must keep the same playlist ids, so clients see an update
	// rather than a new playlist appearing every day.
	ids := map[string]string{}
	for _, r := range first {
		ids[r.Kind+"|"+r.Key] = r.PlaylistID
	}
	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5, RefreshIntervalMins: 60}); err != nil {
		t.Fatal(err)
	}
	second, err := d.ListRecommendations(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range second {
		if ids[r.Kind+"|"+r.Key] != r.PlaylistID {
			t.Errorf("%s got a new playlist id", r.Key)
		}
	}

	// The playlist is visible through the normal playlist table.
	_, tracks, err := d.GetPlaylist(ctx, second[0].PlaylistID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) == 0 {
		t.Error("playlist has no tracks")
	}

	// Dropping a cluster removes the stale playlist.
	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 1, Size: 5}); err != nil {
		t.Fatal(err)
	}
	after, err := d.ListRecommendations(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	clusters := 0
	for _, r := range after {
		if r.Kind == "cluster" {
			clusters++
		}
	}
	if clusters != 1 {
		t.Errorf("cluster playlists = %d, want 1 after reducing k", clusters)
	}
}

// Most clients only send scrobbles, which carry no position. Repeated plays
// must still be enough to resurface a track.
func TestRediscoverWorksWithoutPositions(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	base := time.Now().Add(-60 * 24 * time.Hour).Unix()
	for i, id := range []string{"folk-a", "folk-b", "folk-c", "folk-d", "folk-e"} {
		for p := 0; p < 2; p++ {
			if _, err := d.ExecContext(ctx, `
				INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
					track_duration_ms, completion_ratio, was_skipped, session_id, counted)
				VALUES (?, 'u1', ?, ?, 0, 180000, 0, 0, 'symfonium', 1)`,
				id+string(rune('a'+p)), id, base+int64(i)*3600+int64(p)); err != nil {
				t.Fatal(err)
			}
		}
	}

	taste, err := d.TrackTaste(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if taste["folk-a"].HasCompletion {
		t.Error("bare scrobbles should not report a completion")
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5})
	if err != nil {
		t.Fatal(err)
	}
	var rediscover *Generated
	for i := range got {
		if got[i].Kind == "rediscover" {
			rediscover = &got[i]
		}
	}
	if rediscover == nil {
		t.Fatal("no Rediscover playlist from repeated scrobbles")
	}
	if rediscover.TrackIDs[0] != "folk-a" {
		t.Errorf("first = %s, want the oldest repeated track", rediscover.TrackIDs[0])
	}
}

func summarize(got []Generated) []string {
	out := make([]string, len(got))
	for i, g := range got {
		out[i] = g.Kind + ":" + g.Name
	}
	return out
}

func TestPairNameIsOrderIndependent(t *testing.T) {
	mk := func(pop, kpop, untagged int) (map[string]db.Track, map[string]db.AudioFeatures, []string) {
		byID := map[string]db.Track{}
		features := map[string]db.AudioFeatures{}
		var ids []string
		add := func(id, genre string) {
			byID[id] = db.Track{ID: id, Genre: genre, ArtistID: "a-" + id, ArtistName: id}
			features[id] = db.AudioFeatures{TrackID: id, BPM: f(120), Energy: f(0.5), Brightness: f(0.5)}
			ids = append(ids, id)
		}
		for i := 0; i < pop; i++ {
			add("pop-"+itoa(i), "Pop")
		}
		for i := 0; i < kpop; i++ {
			add("kpop-"+itoa(i), "K-Pop")
		}
		for i := 0; i < untagged; i++ {
			add("u-"+itoa(i), "")
		}
		return byID, features, ids
	}

	// Neither tag reaches 25 % alone (4/17), but together they do. Pop is the
	// more common tag in one case and K-Pop in the other; the label must match.
	byID, features, ids := mk(4, 3, 10)
	first := pickName(ids, byID, features, map[string]bool{})
	byID, features, ids = mk(3, 4, 10)
	second := pickName(ids, byID, features, map[string]bool{})
	if first != second {
		t.Fatalf("pair name depends on tag order: %q vs %q", first, second)
	}
}

func TestPickNameUsesTagPair(t *testing.T) {
	byID := map[string]db.Track{}
	features := map[string]db.AudioFeatures{}
	var ids []string
	add := func(id, genre string) {
		byID[id] = db.Track{ID: id, Genre: genre, ArtistID: "a-" + id, ArtistName: id}
		features[id] = db.AudioFeatures{TrackID: id, BPM: f(140), Energy: f(0.7), Brightness: f(0.6)}
		ids = append(ids, id)
	}
	for i := 0; i < 3; i++ {
		add("pop-"+itoa(i), "Pop")
		add("kpop-"+itoa(i), "K-Pop")
	}
	for i := 0; i < 8; i++ {
		add("untagged-"+itoa(i), "")
	}

	// Equal counts break alphabetically, so the order is stable across runs.
	got := pickName(ids, byID, features, map[string]bool{})
	if got != "For You · K-Pop & Pop" {
		t.Errorf("name = %q, want the two-tag label", got)
	}

	// A name already taken by another cluster is not reused.
	used := map[string]bool{"for you · k-pop & pop": true}
	if got := pickName(ids, byID, features, used); got == "For You · K-Pop & Pop" {
		t.Errorf("reused a taken name")
	}
}

func itoa(v int) string { return strconv.Itoa(v) }

func TestFreshRotatesSoonerThanClusters(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	base := time.Now().Add(-90 * 24 * time.Hour).Unix()
	for i, id := range []string{"folk-a", "folk-b", "folk-c", "folk-d", "folk-e"} {
		if _, err := d.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'u1', ?, ?, 180000, 180000, 1.0, 0, 'x', 1)`,
			"e"+id, id, base+int64(i)*3600); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5}); err != nil {
		t.Fatal(err)
	}
	recs, err := d.ListRecommendations(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range recs {
		switch r.Kind {
		case "fresh", "rediscover":
			seen[r.Kind] = true
			if r.RefreshIntervalMins != DefaultFreshIntervalMins {
				t.Errorf("%s interval = %d, want %d", r.Kind, r.RefreshIntervalMins, DefaultFreshIntervalMins)
			}
		default:
			if r.RefreshIntervalMins != DefaultRefreshIntervalMins {
				t.Errorf("%s interval = %d, want %d", r.Kind, r.RefreshIntervalMins, DefaultRefreshIntervalMins)
			}
		}
	}
	if !seen["fresh"] || !seen["rediscover"] {
		t.Fatalf("expected fresh and rediscover, got %v", summarizeRecs(recs))
	}
}

func summarizeRecs(recs []db.Recommendation) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.Kind
	}
	return out
}

// play records a completed play for the given tracks, oldest first.
func play(t *testing.T, d *db.DB, ids ...string) {
	t.Helper()
	base := time.Now().Add(-90 * 24 * time.Hour).Unix()
	for i, id := range ids {
		if _, err := d.ExecContext(context.Background(), `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'u1', ?, ?, 180000, 180000, 1.0, 0, 'x', 1)`,
			"pe-"+id, id, base+int64(i)*3600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListeningPoolFollowsPlays(t *testing.T) {
	var ids []string
	vectors := map[string][]float32{}
	for i := 0; i < 40; i++ {
		id := "folk-" + itoa(i)
		ids = append(ids, id)
		vectors[id] = vec(0, 1, float32(i)/60)
		id = "metal-" + itoa(i)
		ids = append(ids, id)
		vectors[id] = vec(300, 301, float32(i)/60)
	}

	// Two folk plays in a 80-track library. The neighbourhood must not reach
	// into the metal region just because the pool has room.
	pool := listeningPool(ids, vectors, []string{"folk-3", "folk-7"}, 10, 15)
	// Two overlapping 10-neighbourhoods: at least 10 distinct, at most the cap.
	if len(pool) < 10 || len(pool) > 15 {
		t.Fatalf("pool has %d tracks, want 10..15", len(pool))
	}
	for _, id := range pool {
		if !strings.HasPrefix(id, "folk-") {
			t.Errorf("pool contains %s, which is not near the plays", id)
		}
	}
}

func TestClustersStayInTheListeningNeighbourhood(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	play(t, d, "folk-a", "folk-b", "folk-c", "folk-d", "folk-e")

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 10})
	if err != nil {
		t.Fatal(err)
	}

	bestFolk := 0
	for _, g := range got {
		if g.Kind != "cluster" {
			continue
		}
		folk := 0
		for _, id := range g.TrackIDs {
			if strings.HasPrefix(id, "folk-") {
				folk++
			}
		}
		if folk > bestFolk {
			bestFolk = folk
		}
	}
	if bestFolk < 5 {
		t.Errorf("no cluster reflects the folk listening (best %d/10 folk)", bestFolk)
	}
}

func TestGeneratedNamesAreUnique(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	// Plays on both genres so clusters and anchors compete for the same labels.
	play(t, d, "folk-a", "folk-b", "folk-c", "metal-a", "metal-b")

	got, err := Generate(ctx, d, Options{
		UserID:   "u1",
		Clusters: 3,
		Size:     6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("nothing generated")
	}

	seen := map[string]string{}
	for _, g := range got {
		if prev, ok := seen[g.Name]; ok {
			t.Errorf("duplicate playlist name %q from %s and %s", g.Name, prev, g.Kind)
		}
		seen[g.Name] = g.Kind
	}
}

// playAt records a play (or a skip) at an explicit time.
func playAt(t *testing.T, d *db.DB, id string, at int64, skipped bool) {
	t.Helper()
	skip := 0
	if skipped {
		skip = 1
	}
	if _, err := d.ExecContext(context.Background(), `
		INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
			track_duration_ms, completion_ratio, was_skipped, session_id, counted)
		VALUES (?, 'u1', ?, ?, 120000, 180000, 0.1, ?, 's', 1)`,
		fmt.Sprintf("pe-%s-%d-%v", id, at, skipped), id, at, skip); err != nil {
		t.Fatal(err)
	}
}

func TestOnRepeat(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	now := time.Now().Unix()
	folk := []string{"folk-a", "folk-b", "folk-c", "folk-d", "folk-e", "folk-f", "folk-g", "folk-h"}
	for _, id := range folk {
		for i := 0; i < 3; i++ {
			// Distinct timestamps so the merge window does not fold them.
			playAt(t, d, id, now-int64(3600+i*1800), false)
		}
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 6})
	if err != nil {
		t.Fatal(err)
	}

	var repeat *Generated
	for i := range got {
		if got[i].Kind == "repeat" {
			repeat = &got[i]
		}
		if got[i].Reason == "" {
			t.Errorf("%s has no reason", got[i].Name)
		}
	}
	if repeat == nil {
		t.Fatalf("no On Repeat playlist: %v", summarize(got))
	}
	if repeat.Name != "On Repeat" {
		t.Errorf("name = %q", repeat.Name)
	}
	for _, id := range repeat.TrackIDs {
		if !strings.HasPrefix(id, "folk-") {
			t.Errorf("On Repeat contains %s, which was not played", id)
		}
	}
}

func TestSkippedTracksAreSuppressed(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()
	now := time.Now().Unix()

	// folk-a is played and then skipped twice in the last hour.
	playAt(t, d, "folk-a", now-7200, false)
	playAt(t, d, "folk-a", now-120, true)
	playAt(t, d, "folk-a", now-60, true)
	for _, id := range []string{"folk-b", "folk-c", "folk-d", "folk-e", "folk-f", "folk-g"} {
		playAt(t, d, id, now-3600, false)
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range got {
		for _, id := range g.TrackIDs {
			if id == "folk-a" {
				t.Errorf("%s still contains a twice-skipped track", g.Name)
			}
		}
	}
}

// regionLibrary builds two acoustically distant groups so a new listening
// region can be distinguished from the dominant one.
func regionLibrary(t *testing.T, d *db.DB, rock, reggaeton int) []string {
	t.Helper()
	ctx := context.Background()
	artists := []struct{ id, name string }{
		{"a-rock1", "Rock One"}, {"a-rock2", "Rock Two"},
		{"a-reg1", "Reggaeton One"}, {"a-reg2", "Reggaeton Two"},
	}
	for _, a := range artists {
		if err := d.UpsertArtist(ctx, a.id, a.name, a.name); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAlbum(ctx, "al-"+a.id, a.id, "Album "+a.name, "Album "+a.name, 2024, "", ""); err != nil {
			t.Fatal(err)
		}
	}

	var ids []string
	add := func(id, artist string, region int) {
		if err := d.UpsertTrack(ctx, db.Track{
			ID: id, ArtistID: artist, AlbumID: "al-" + artist,
			Title: id, SortTitle: id, TrackNumber: 1, DiscNumber: 1,
			Genre: "Test", DurationMS: 180_000, Bitrate: 900, SampleRate: 44_100,
			Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: "/music/" + id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		v := make([]float32, db.EmbeddingDim)
		v[region] = 1
		v[region+1] = 0.1
		if err := d.UpsertTrackEmbedding(ctx, id, "test", v); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAudioFeatures(ctx, db.AudioFeatures{
			TrackID: id, BPM: f(120), Energy: f(0.6), Brightness: f(0.5),
			MusicalKey: "8A", Analyzer: db.AnalyzerName,
		}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for i := 0; i < rock; i++ {
		add(fmt.Sprintf("rock-%03d", i), []string{"a-rock1", "a-rock2"}[i%2], 0)
	}
	for i := 0; i < reggaeton; i++ {
		add(fmt.Sprintf("reg-%03d", i), []string{"a-reg1", "a-reg2"}[i%2], 300)
	}
	return ids
}

func TestNewListeningRegionClaimsACluster(t *testing.T) {
	d := openDB(t)
	seed(t, d) // gives the user a row to attach plays to
	ctx := context.Background()
	ids := regionLibrary(t, d, 80, 14)

	now := time.Now().Unix()
	// A long rock history, then a short but distinct reggaeton burst.
	for _, id := range ids[:20] {
		playAt(t, d, id, now-86400, false)
	}
	var reg []string
	for _, id := range ids {
		if strings.HasPrefix(id, "reg-") {
			reg = append(reg, id)
		}
	}
	for i, id := range reg[:6] {
		playAt(t, d, id, now-3600+int64(i), false)
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 3, Size: 10})
	if err != nil {
		t.Fatal(err)
	}

	best := 0
	var bestName string
	for _, g := range got {
		if g.Kind != "cluster" {
			continue
		}
		n := 0
		for _, id := range g.TrackIDs {
			if strings.HasPrefix(id, "reg-") {
				n++
			}
		}
		if n > best {
			best, bestName = n, g.Name
		}
	}
	if best < 5 {
		t.Fatalf("the reggaeton burst did not claim a playlist (best %d/10 in %q): %v",
			best, bestName, summarize(got))
	}
}

func TestCoListenGraph(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	byID := map[string]db.Track{}
	for _, spec := range []struct{ id, artist, name string }{
		{"t-a", "artist-a", "A"},
		{"t-b", "artist-b", "B"},
		{"t-c", "artist-c", "C"},
	} {
		if err := d.UpsertArtist(ctx, spec.artist, spec.name, spec.name); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAlbum(ctx, "al-"+spec.artist, spec.artist, "Album "+spec.name, "Album "+spec.name, 2024, "", ""); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertTrack(ctx, db.Track{
			ID: spec.id, ArtistID: spec.artist, AlbumID: "al-" + spec.artist,
			Title: spec.id, SortTitle: spec.id, TrackNumber: 1, DiscNumber: 1,
			DurationMS: 180_000, FilePath: "/music/" + spec.id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		byID[spec.id] = db.Track{ID: spec.id, ArtistID: spec.artist, ArtistName: spec.name}
	}
	now := time.Now()

	insert := func(id, track string, at int64, session string) {
		t.Helper()
		if _, err := d.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'u1', ?, ?, 1000, 180000, 0.1, 0, ?, 1)`, id, track, at, session); err != nil {
			t.Fatal(err)
		}
	}
	// A and B in one session; C three hours later.
	insert("e1", "t-a", now.Add(-2*time.Hour).Unix(), "s1")
	insert("e2", "t-b", now.Add(-2*time.Hour+time.Minute).Unix(), "s1")
	insert("e3", "t-c", now.Add(time.Hour).Unix(), "s2")

	g := buildCoListen(ctx, d, "u1", byID, now)
	if g == nil {
		t.Fatal("no graph built")
	}
	if a := g.affinity("artist-b", map[string]bool{"artist-a": true}); a != 1 {
		t.Errorf("A<->B affinity = %v, want 1", a)
	}
	if a := g.affinity("artist-c", map[string]bool{"artist-a": true}); a != 0 {
		t.Errorf("A<->C affinity = %v, want 0 (different sessions)", a)
	}
}

func TestNarrativeOrderBuildsAnArc(t *testing.T) {
	// Twelve tracks with shuffled energies.
	energies := []float64{0.2, 0.9, 0.35, 0.75, 0.15, 0.85, 0.4, 0.95, 0.25, 0.7, 0.45, 0.6}
	features := map[string]db.AudioFeatures{}
	var ids []string
	for i, e := range energies {
		id := "n-" + itoa(i)
		ids = append(ids, id)
		v := e
		features[id] = db.AudioFeatures{TrackID: id, Energy: &v, BPM: f(120), MusicalKey: "8A"}
	}

	got := narrativeOrder(ids, features)
	if len(got) != len(ids) {
		t.Fatalf("length changed: %d -> %d", len(ids), len(got))
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("duplicate %s", id)
		}
		seen[id] = true
	}

	peak, peakAt := 0.0, 0
	for i, id := range got {
		if e := *features[id].Energy; e > peak {
			peak, peakAt = e, i
		}
	}
	if peakAt <= 2 || peakAt >= len(got)-2 {
		t.Errorf("peak energy at position %d/%d, want a middle peak (%v)", peakAt, len(got), got)
	}
	if *features[got[0]].Energy >= peak {
		t.Errorf("playlist opens at peak energy")
	}
}

func TestHeldOutTracksAreRecovered(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	// 60 tracks in four regions; the user listens to 10 of region A.
	ids := regionLibrary(t, d, 30, 30)
	now := time.Now().Unix()
	var regionA []string
	for _, id := range ids {
		if strings.HasPrefix(id, "rock-") {
			regionA = append(regionA, id)
		}
	}
	if len(regionA) != 30 {
		t.Fatalf("expected 30 rock tracks, got %d", len(regionA))
	}
	for _, id := range regionA[:10] {
		playAt(t, d, id, now-3600, false)
	}

	got, err := Generate(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 15})
	if err != nil {
		t.Fatal(err)
	}

	shown := map[string]bool{}
	for _, g := range got {
		for _, id := range g.TrackIDs {
			if strings.HasPrefix(id, "rock-") {
				shown[id] = true
			}
		}
	}
	heldOut := regionA[10:]
	recovered := 0
	for _, id := range heldOut {
		if shown[id] {
			recovered++
		}
	}
	recall := float64(recovered) / float64(len(heldOut))
	t.Logf("held-out recall@%d: %d/%d (%.0f%%)", 30, recovered, len(heldOut), recall*100)
	if recall < 0.5 {
		t.Fatalf("recommendations recovered only %d/%d held-out tracks", recovered, len(heldOut))
	}
}

func TestAutoClusterCount(t *testing.T) {
	cases := []struct{ n, want int }{
		{0, minClusters},
		{8, minClusters},
		{32, 2},
		{100, 4},
		{400, maxClusters},
		{20000, maxClusters},
	}
	for _, c := range cases {
		if got := autoClusterCount(c.n); got != c.want {
			t.Errorf("autoClusterCount(%d) = %d, want %d", c.n, got, c.want)
		}
	}
}

// The old scheme named every slot "For You · Mix N". A 16-track library now
// yields two regions named after their real anchors.
func TestClustersUseAnchorNamesNotSlots(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	got, err := Generate(context.Background(), d, Options{UserID: "u1", Size: 6})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, g := range got {
		if g.Kind != "cluster" {
			continue
		}
		if strings.HasPrefix(g.Name, "For You · Mix") {
			t.Errorf("cluster still has a slot name: %q", g.Name)
		}
		names[g.Name] = true
	}
	for _, want := range []string{"For You · Folk", "For You · Metal"} {
		if !names[want] {
			t.Errorf("missing %q in %v", want, summarize(got))
		}
	}
	if len(names) != 2 {
		t.Errorf("cluster names = %v, want two", names)
	}
}

// capPerArtist keeps an artist to three tracks in a 30-track list, so the
// track-level namer cannot see an artist phase. The seed history can.
func TestClusterNamesUseDominantSeedArtist(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	play(t, d, "folk-a", "folk-b", "folk-c", "folk-d", "folk-e", "folk-f", "folk-g", "folk-h")

	got, err := Generate(context.Background(), d, Options{UserID: "u1", Clusters: 2, Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range got {
		if g.Kind == "cluster" && g.Name == "For You · Folk Artist" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no artist-named cluster in %v", summarize(got))
	}
}

// The first refresh after the upgrade renames "For You · Mix N" rows once.
func TestRefreshRenamesLegacyMixSlots(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5}); err != nil {
		t.Fatal(err)
	}
	var playlistID string
	if err := d.QueryRowContext(ctx, `
		SELECT playlist_id FROM recommendation_playlists
		WHERE user_id = 'u1' AND kind = 'cluster' AND key = 'cluster-1'`).Scan(&playlistID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE recommendation_playlists SET name = 'For You · Mix 1'
		 WHERE user_id = 'u1' AND key = 'cluster-1'`,
		`UPDATE playlists SET name = 'For You · Mix 1' WHERE id = ?`,
	} {
		if _, err := d.ExecContext(ctx, q, playlistID); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5}); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := d.QueryRowContext(ctx, `
		SELECT name FROM recommendation_playlists
		WHERE user_id = 'u1' AND key = 'cluster-1'`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(name, "For You · Mix ") {
		t.Fatalf("legacy slot name survived a refresh: %q", name)
	}
}

// Once a slot has an anchor name, later refreshes keep it: a rename looks like
// a new playlist in clients that dedupe by name.
func TestRefreshKeepsAnAnchorName(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	ctx := context.Background()

	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5}); err != nil {
		t.Fatal(err)
	}
	var playlistID string
	if err := d.QueryRowContext(ctx, `
		SELECT playlist_id FROM recommendation_playlists
		WHERE user_id = 'u1' AND kind = 'cluster' AND key = 'cluster-1'`).Scan(&playlistID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE recommendation_playlists SET name = 'For You · Custom'
		 WHERE user_id = 'u1' AND key = 'cluster-1'`,
		`UPDATE playlists SET name = 'For You · Custom' WHERE id = ?`,
	} {
		if _, err := d.ExecContext(ctx, q, playlistID); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := Refresh(ctx, d, Options{UserID: "u1", Clusters: 2, Size: 5}); err != nil {
		t.Fatal(err)
	}
	var recName, playlistName string
	if err := d.QueryRowContext(ctx, `
		SELECT r.name, p.name FROM recommendation_playlists r
		JOIN playlists p ON p.id = r.playlist_id
		WHERE r.user_id = 'u1' AND r.key = 'cluster-1'`).Scan(&recName, &playlistName); err != nil {
		t.Fatal(err)
	}
	if recName != "For You · Custom" || playlistName != "For You · Custom" {
		t.Fatalf("name = %q / %q, want the frozen anchor", recName, playlistName)
	}
}

// Genre anchors and semantic presets were library-wide, so every account got
// the same 30 tracks. Recommendations are clusters, Fresh and On Repeat only.
func TestGenerateCreatesNoLibraryShelves(t *testing.T) {
	d := openDB(t)
	seed(t, d)
	play(t, d, "folk-a", "folk-b", "folk-c", "metal-a", "metal-b", "metal-c")

	got, err := Generate(context.Background(), d, Options{UserID: "u1", Clusters: 3, Size: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range got {
		switch g.Kind {
		case "cluster", "fresh", "rediscover", "repeat":
		default:
			t.Errorf("unexpected generated playlist kind %q (%s)", g.Kind, g.Name)
		}
	}
}

// Each cluster explains itself from its own tracks, not from one global seed
// set shared by every playlist.
func TestClusterReasonsDescribeTheirOwnTracks(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	got, err := Generate(context.Background(), d, Options{UserID: "u1", Size: 6})
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]bool{}
	for _, g := range got {
		if g.Kind == "cluster" {
			reasons[g.Reason] = true
		}
	}
	if len(reasons) < 2 {
		t.Fatalf("clusters share one reason: %v", summarize(got))
	}
}

// A library can be uniformly uptempo, so several clusters reach the mood
// branch. The second one must say something ("Driving Uptempo · Eve"), not
// become "Driving Uptempo 2".
func TestMoodNamesAreQualifiedNotNumbered(t *testing.T) {
	names := []string{"Ado", "Eve", "IU", "Joji", "Kano", "LiSA",
		"Miku", "Nana", "Owl", "Pia", "Quinn", "Rin"}
	byID := map[string]db.Track{}
	features := map[string]db.AudioFeatures{}
	for i, name := range names {
		id := fmt.Sprintf("t%d", i)
		byID[id] = db.Track{ID: id, Title: id, ArtistID: fmt.Sprintf("a%d", i), ArtistName: name}
		features[id] = db.AudioFeatures{TrackID: id, BPM: f(150), Energy: f(0.9), Brightness: f(0.5)}
	}
	first := []string{"t0", "t1", "t2", "t3", "t4", "t5"}
	second := []string{"t6", "t7", "t8", "t9", "t10", "t11"}

	used := map[string]bool{}
	if got := pickName(first, byID, features, used); got != "For You · Driving Uptempo" {
		t.Fatalf("first mood name = %q", got)
	}
	if got := pickName(second, byID, features, used); got != "For You · Driving Uptempo · Miku" {
		t.Fatalf("second mood name = %q, want a qualifier", got)
	}
}
