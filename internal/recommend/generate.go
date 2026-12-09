// Package recommend generates personal playlists from sound clusters and
// listening history.
//
// Clusters alone are segmentation, not recommendation: a "Metal" cluster is
// just a genre bucket. What makes these personal is the second axis — completion
// history. Each cluster playlist is ordered by similarity to the cluster centre
// (so it sounds coherent), while "Rediscover" and "Fresh Finds" use what the
// user actually finished, forgot, or never heard.
package recommend

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	"soncore/internal/db"
	"soncore/internal/mix"
)

const (
	// DefaultRefreshIntervalMins is daily regeneration for the clusters.
	DefaultRefreshIntervalMins = 1440
	// DefaultFreshIntervalMins is 6 h: a track just played should leave Fresh
	// the same day, not tomorrow.
	DefaultFreshIntervalMins = 360
	// DefaultSize is the number of tracks per generated playlist.
	DefaultSize = 30
	// RediscoverAfter is how long a loved track must rest before resurfacing.
	RediscoverAfter = 30 * 24 * time.Hour
	// maxPerArtist keeps one artist from owning a playlist.
	maxPerArtist = 3
	// maxClusterSample bounds k-means input. byID stays complete so
	// names/reasons still resolve for every sampled track; clustering a
	// deterministic sample keeps a 100k-track install from spending minutes per
	// user per refresh.
	maxClusterSample = 12000
	// autoCluster bounds. The lower bound keeps two regions from being split
	// into a single undifferentiated shelf; the upper bound keeps the playlist
	// drawer readable once Fresh/Rediscover/On Repeat are added. Choosing the
	// exact k from cluster quality is backlog work (B-16).
	minClusters = 2
	maxClusters = 6
	// minRepeatTracks is the smallest On Repeat worth creating.
	minRepeatTracks = 5
	// maxOverlap is the share of the shorter list that may already appear in
	// another generated playlist before the new one is dropped as a duplicate.
	maxOverlap = 0.6
	// maxTasteSeeds caps how many played tracks define the neighbourhood; the
	// pool score is a max over seeds, so more than this is wasted work.
	maxTasteSeeds = 64
)

// Options controls generation.
type Options struct {
	UserID string
	// Clusters and Size default to an automatically chosen count (see
	// autoClusterCount) and DefaultSize.
	Clusters int
	Size     int
	// RefreshIntervalMins is stored with each generated playlist (default
	// daily). Fresh and Rediscover use FreshIntervalMins instead because they
	// should turn over the same day they were listened to.
	RefreshIntervalMins int
	// FreshIntervalMins is the cadence for fresh/rediscover (default 6 h).
	FreshIntervalMins int
	// Now is injectable for tests.
	Now time.Time
}

// intervalFor picks the regeneration cadence for a kind of playlist.
func (o Options) intervalFor(kind string) int {
	base := o.RefreshIntervalMins
	if base <= 0 {
		base = DefaultRefreshIntervalMins
	}
	switch kind {
	case "fresh", "rediscover", "repeat":
		if o.FreshIntervalMins > 0 {
			return o.FreshIntervalMins
		}
		return DefaultFreshIntervalMins
	}
	return base
}

// autoClusterCount chooses how many playlist regions to make from the amount
// of evidence available.
//
// It is deliberately a size heuristic, not a quality metric: 1,900 analysed
// tracks support six regions, while twenty listens cannot support more than a
// couple. Choosing k from cluster quality (silhouette, intersection coherence)
// is backlog work B-16; this only replaces the old fixed three.
func autoClusterCount(n int) int {
	if n <= 0 {
		return minClusters
	}
	k := int(math.Round(math.Sqrt(float64(n) / 8)))
	if k < minClusters {
		k = minClusters
	}
	if k > maxClusters {
		k = maxClusters
	}
	return k
}

func (o Options) now() time.Time {
	if o.Now.IsZero() {
		return time.Now()
	}
	return o.Now
}

// Generated is one playlist to materialise.
type Generated struct {
	Kind     string
	Key      string
	Name     string
	TrackIDs []string
	// Reason is the listener-facing "why this playlist". It is written to the
	// playlist comment so clients that show it (Symfonium) explain it too.
	Reason string
}

// Generate builds every recommendation playlist for a user. It is pure with
// respect to the database (no writes); Refresh persists the result.
func Generate(ctx context.Context, d *db.DB, opt Options) ([]Generated, error) {
	size := opt.Size
	if size <= 0 {
		size = DefaultSize
	}

	tracks, features, err := d.TracksWithFeatures(ctx)
	if err != nil {
		return nil, err
	}
	embeddings, err := d.AllTrackEmbeddings(ctx)
	if err != nil {
		return nil, err
	}
	if len(embeddings) == 0 {
		// No CLAP model/backfill yet: fall back to the 22-d acoustic vectors so
		// recommendations still work.
		embeddings, err = d.AllTrackVectors(ctx)
		if err != nil {
			return nil, err
		}
	}
	taste, err := d.TrackTaste(ctx, opt.UserID)
	if err != nil {
		return nil, err
	}

	// Tracks the listener keeps skipping are not recommendations right now.
	// Drop them from the catalogue view so clusters and Fresh both inherit the
	// veto.
	suppressed := suppressedSet(taste)

	byID := make(map[string]db.Track, len(tracks))
	ids := make([]string, 0, len(tracks))
	for _, t := range tracks {
		if len(embeddings[t.ID]) == 0 || suppressed[t.ID] {
			continue
		}
		byID[t.ID] = t
		ids = append(ids, t.ID)
	}
	if len(ids) < 8 {
		return nil, nil
	}
	// Deterministic stride sample: same library, same clusters. byID stays
	// complete so names/reasons still resolve for every sampled track.
	if len(ids) > maxClusterSample {
		step := float64(len(ids)) / float64(maxClusterSample)
		sampled := make([]string, maxClusterSample)
		for i := range sampled {
			sampled[i] = ids[int(float64(i)*step)]
		}
		ids = sampled
	}

	var out []Generated

	usedNames := map[string]bool{}

	// ---------------------------------------------------------------- clusters
	weights := make(map[string]float64, len(ids))
	for _, id := range ids {
		weights[id] = tasteWeight(taste[id], opt.now())
	}
	co := buildCoListen(ctx, d, opt.UserID, byID, opt.now())
	played := tasteSeeds(taste, ids)
	clusters := opt.Clusters
	if clusters <= 0 {
		evidence := len(ids)
		if len(taste) >= minTastePlays {
			evidence = len(taste)
		}
		clusters = autoClusterCount(evidence)
	}
	out = append(out, buildClusters(ids, embeddings, weights, taste, byID, features,
		played, clusters, size, usedNames, co)...)

	// ------------------------------------------------------------- rediscover
	var forgotten []string
	cutoff := opt.now().Add(-RediscoverAfter).Unix()
	for id, t := range taste {
		if len(embeddings[id]) == 0 {
			continue
		}
		if t.LastPlayedAt == 0 || t.LastPlayedAt > cutoff {
			continue
		}
		// With positions: "loved" means actually finished. Without them
		// (bare scrobbles from most clients) repeated plays are the best proxy.
		loved := (t.HasCompletion && t.AvgCompletion >= 0.8) || (!t.HasCompletion && t.Plays >= 2)
		if loved {
			forgotten = append(forgotten, id)
		}
	}
	sort.Slice(forgotten, func(i, j int) bool {
		a, b := taste[forgotten[i]], taste[forgotten[j]]
		if a.Plays != b.Plays {
			return a.Plays > b.Plays
		}
		if a.LastPlayedAt != b.LastPlayedAt {
			return a.LastPlayedAt < b.LastPlayedAt
		}
		return forgotten[i] < forgotten[j]
	})
	if len(forgotten) >= 5 {
		prior := map[string]float64{}
		for i, id := range forgotten {
			prior[id] = 1 - float64(i)/float64(len(forgotten)+1)
		}
		if ordered := order(forgotten, size, func(id string) float64 { return prior[id] }, features, embeddings, taste); len(ordered) > 0 {
			out = append(out, Generated{
				Kind:     "rediscover",
				Key:      "rediscover",
				Name:     "Rediscover",
				TrackIDs: ordered,
				Reason:   "Finished a while ago and not heard since — worth another listen.",
			})
		}
	}

	// ------------------------------------------------------------------ fresh
	// Unplayed tracks nearest to what the user actually finishes.
	if len(taste) >= 5 {
		tasteVec, ok := tasteCentroid(taste, embeddings)
		if !ok {
			return out, nil
		}
		var fresh []string
		for _, id := range ids {
			if _, played := taste[id]; played {
				continue
			}
			fresh = append(fresh, id)
		}
		if len(fresh) >= 8 {
			tasteArtists := artistSet(keysOf(taste), byID)
			ranked := rankBySimilarity(fresh, tasteVec, embeddings)
			if ordered := order(ranked, size, func(id string) float64 {
				p := similarity(embeddings[id], tasteVec)
				if b := co.affinity(artistKey(byID[id]), tasteArtists); b > 0 {
					p = math.Min(1, p+0.18*b)
				}
				return p
			}, features, embeddings, taste); len(ordered) > 0 {
				out = append(out, Generated{
					Kind:     "fresh",
					Key:      "fresh",
					Name:     "Fresh Finds",
					TrackIDs: ordered,
					Reason:   "Never played, picked for sounding like what you finish.",
				})
			}
		}
	}

	// -------------------------------------------------------------- on repeat
	// The "you listen to this a lot" playlist: recent, repeated, finished.
	var repeat []string
	for id, t := range taste {
		if len(embeddings[id]) == 0 {
			continue
		}
		if t.Plays30d < 3 || t.RecentSkips >= 2 || t.Rating == 1 {
			continue
		}
		repeat = append(repeat, id)
	}
	sort.Slice(repeat, func(i, j int) bool {
		a, b := taste[repeat[i]], taste[repeat[j]]
		if a.Plays30d != b.Plays30d {
			return a.Plays30d > b.Plays30d
		}
		if a.LastPlayedAt != b.LastPlayedAt {
			return a.LastPlayedAt > b.LastPlayedAt
		}
		return repeat[i] < repeat[j]
	})
	if len(repeat) >= minRepeatTracks {
		prior := map[string]float64{}
		for i, id := range repeat {
			prior[id] = 1 - float64(i)/float64(len(repeat)+1)
		}
		if ordered := order(repeat, size, func(id string) float64 {
			return prior[id]
		}, features, embeddings, taste); len(ordered) >= minRepeatTracks {
			out = append(out, Generated{
				Kind:     "repeat",
				Key:      "repeat",
				Name:     "On Repeat",
				TrackIDs: ordered,
				Reason:   "The tracks you keep coming back to — three or more plays this month.",
			})
		}
	}

	return out, nil
}

// overlapsAny reports whether more than `threshold` of the shorter list is
// already present in any generated playlist.
func overlapsAny(candidate []string, existing []Generated, threshold float64) bool {
	small := map[string]bool{}
	for _, id := range candidate {
		small[id] = true
	}
	for _, g := range existing {
		if len(g.TrackIDs) == 0 || len(small) == 0 {
			continue
		}
		shared := 0
		for _, id := range g.TrackIDs {
			if small[id] {
				shared++
			}
		}
		denom := len(small)
		if len(g.TrackIDs) < denom {
			denom = len(g.TrackIDs)
		}
		if denom > 0 && float64(shared)/float64(denom) > threshold {
			return true
		}
	}
	return false
}

// Refresh regenerates the user's recommendations and removes playlists that no
// longer apply (for example after changing the cluster count).
func Refresh(ctx context.Context, d *db.DB, opt Options) (int, error) {
	generated, err := Generate(ctx, d, opt)
	if err != nil {
		return 0, err
	}

	// "Generated nothing" is not the same as "nothing applies". An embedding
	// backfill gap, a missing CLAP model or a temporarily small analysed set
	// used to delete every existing recommendation playlist. Keep them until
	// generation can actually see the library again.
	if len(generated) == 0 {
		if n, err := d.CountTracks(ctx); err == nil && n > 0 {
			return 0, nil
		}
	}

	existing, err := d.ListRecommendations(ctx, opt.UserID)
	if err != nil {
		return 0, err
	}
	byKey := make(map[string]db.Recommendation, len(existing))
	for _, r := range existing {
		byKey[r.Kind+"|"+r.Key] = r
	}

	for _, g := range generated {
		key := g.Kind + "|" + g.Key
		prev := byKey[key]
		delete(byKey, key)

		// Keep the name a slot already has so a content shift does not look
		// like a new playlist in clients that dedupe by name. The old
		// "For You · Mix N" labels are renamed once to the anchor name.
		name := g.Name
		if prev.Name != "" && !legacySlotName(prev.Name) {
			name = prev.Name
		}

		_, err := d.SaveRecommendation(ctx, db.Recommendation{
			ID:                  prev.ID,
			PlaylistID:          prev.PlaylistID,
			UserID:              opt.UserID,
			Kind:                g.Kind,
			Key:                 g.Key,
			Name:                name,
			Comment:             g.Reason,
			RefreshIntervalMins: opt.intervalFor(g.Kind),
		}, g.TrackIDs)
		if err != nil {
			return 0, err
		}
	}

	for _, stale := range byKey {
		if err := d.DeleteRecommendation(ctx, stale.ID); err != nil {
			return 0, err
		}
	}
	return len(generated), nil
}

// legacySlotName reports the pre-ADR-056 name scheme. Those rows are renamed
// once to an anchor name instead of being frozen like a current slot.
func legacySlotName(name string) bool {
	return name == "For You · Mix" || strings.HasPrefix(name, "For You · Mix ")
}

// ---------------------------------------------------------------- clustering

// coListen is the user's own "these go together" graph, derived from session
// adjacency (the same session id, or plays within half an hour of each other).
// It captures relationships CLAP cannot see: a remix, a feature, an era the
// listener groups together.
type coListen struct {
	edges map[string]map[string]float64
	max   float64
}

const (
	coListenWindow     = 30 * time.Minute
	coListenMaxPerSet  = 20
	coListenMaxSeedAge = 120 * 24 * time.Hour
)

// buildCoListen is best-effort: a missing or short history degrades to no
// graph. Sessions are reconstructed from an explicit session id when the client
// sends one (our player does), otherwise from plays less than half an hour
// apart.
func buildCoListen(ctx context.Context, d *db.DB, userID string, byID map[string]db.Track, now time.Time) *coListen {
	events, err := d.RecentPlayEvents(ctx, userID, now.Add(-coListenMaxSeedAge).Unix(), 5000)
	if err != nil || len(events) < 2 {
		return nil
	}

	graph := &coListen{edges: map[string]map[string]float64{}}
	add := func(sessionArtists []string) {
		for i := 0; i < len(sessionArtists); i++ {
			for j := i + 1; j < len(sessionArtists); j++ {
				a, b := sessionArtists[i], sessionArtists[j]
				if a == b {
					continue
				}
				if graph.edges[a] == nil {
					graph.edges[a] = map[string]float64{}
				}
				if graph.edges[b] == nil {
					graph.edges[b] = map[string]float64{}
				}
				graph.edges[a][b]++
				graph.edges[b][a]++
				if graph.edges[a][b] > graph.max {
					graph.max = graph.edges[a][b]
				}
			}
		}
	}

	var session []string
	seen := map[string]bool{}
	flush := func() {
		if len(session) > 1 {
			add(session)
		}
		session = session[:0]
		seen = map[string]bool{}
	}
	var lastAt int64
	var lastSession string
	for _, e := range events {
		artist := byID[e.TrackID].ArtistID
		if artist == "" {
			artist = byID[e.TrackID].ArtistName
		}
		if artist == "" {
			continue
		}
		newSession := e.SessionID != "" && e.SessionID == lastSession
		gap := e.StartedAt - lastAt
		if e.SessionID == "" {
			newSession = gap <= int64(coListenWindow/time.Second)
		}
		if !newSession && len(session) > 0 {
			flush()
		}
		if !seen[artist] && len(session) < coListenMaxPerSet {
			seen[artist] = true
			session = append(session, artist)
		}
		lastAt = e.StartedAt
		lastSession = e.SessionID
	}
	flush()

	if graph.max <= 0 {
		return nil
	}
	return graph
}

// affinity returns 0..1 for how often `artist` was played in the same session
// as any of the seeds.
func (c *coListen) affinity(artist string, seeds map[string]bool) float64 {
	if c == nil || artist == "" || c.max <= 0 {
		return 0
	}
	row := c.edges[artist]
	if row == nil {
		return 0
	}
	best := 0.0
	for seed := range seeds {
		if v := row[seed]; v > best {
			best = v
		}
	}
	if best <= 0 {
		return 0
	}
	return math.Min(1, best/c.max)
}

// buildClusters produces the "for you" mixes.
//
// With enough listening history the clusters are built from the *plays*: a
// region you actually listen to (a new genre, an artist phase) becomes a seed
// even when the library has more of something else. Without history it falls
// back to clustering the library itself, which is the old behaviour.
func buildClusters(
	ids []string,
	embeddings map[string][]float32,
	weights map[string]float64,
	taste map[string]db.TrackTaste,
	byID map[string]db.Track,
	features map[string]db.AudioFeatures,
	played []string,
	clusters, size int,
	used map[string]bool,
	co *coListen,
) []Generated {
	if len(played) >= minTastePlays {
		return tasteClusters(ids, embeddings, weights, taste, byID, features, played, clusters, size, used, co)
	}
	return libraryClusters(ids, embeddings, weights, taste, byID, features, played, clusters, size, used)
}

const (
	// minTastePlays is the history needed before clusters are built from plays
	// rather than from the library's own density.
	minTastePlays    = 5
	minClusterTracks = 8
)

// tasteClusters clusters the played tracks, then expands each play region into
// a playlist. A burst of reggaeton claims a cluster by weight instead of being
// outvoted by a large rock library.
func tasteClusters(
	ids []string,
	embeddings map[string][]float32,
	weights map[string]float64,
	taste map[string]db.TrackTaste,
	byID map[string]db.Track,
	features map[string]db.AudioFeatures,
	played []string,
	clusters, size int,
	used map[string]bool,
	co *coListen,
) []Generated {
	// Two plays per cluster at most: splitting five tracks into three regions
	// is noise, not taste.
	k := clusters
	if maxK := len(played) / 2; k > maxK {
		k = maxK
	}
	if k < 1 {
		k = 1
	}

	assign, centroids := kmeans(played, embeddings, weights, played, k)
	groups := make(map[int][]string, len(centroids))
	for _, id := range played {
		groups[assign[id]] = append(groups[assign[id]], id)
	}

	// Stable order: the cluster containing the smallest track id comes first,
	// so playlist keys do not shuffle between refreshes.
	orderIdx := make([]int, 0, len(centroids))
	for c := range centroids {
		if len(groups[c]) > 0 {
			orderIdx = append(orderIdx, c)
		}
	}
	sort.Slice(orderIdx, func(i, j int) bool {
		return minID(groups[orderIdx[i]]) < minID(groups[orderIdx[j]])
	})

	var out []Generated
	for _, c := range orderIdx {
		seeds := groups[c]
		centroid := centroids[c]
		seedArtists := artistSet(seeds, byID)
		ranked := rankBySimilarity(ids, centroid, embeddings)
		pool := capPerArtist(ranked, byID)
		ordered := order(pool, size, func(id string) float64 {
			p := similarity(embeddings[id], centroid)
			if b := co.affinity(artistKey(byID[id]), seedArtists); b > 0 {
				p = math.Min(1, p+0.18*b)
			}
			return p
		}, features, embeddings, taste)
		ordered = narrativeOrder(ordered, features)
		if len(ordered) < minClusterTracks {
			continue
		}
		if overlapsAny(ordered, out, maxOverlap) {
			continue
		}
		// Name the playlist after the evidence that produced it: a dominant
		// seed artist, else a genre/tag pair, else its tempo/energy shape.
		// Refresh freezes that name for the life of the slot (ADR-057), so a
		// later shift in contents does not look like a new playlist in
		// name-keyed clients.
		name := clusterName(ordered, seeds, byID, features, used)
		out = append(out, Generated{
			Kind:     "cluster",
			Key:      fmt.Sprintf("cluster-%d", len(out)+1),
			Name:     name,
			TrackIDs: ordered,
			Reason:   clusterReason(ordered, byID, true),
		})
	}
	return out
}

// libraryClusters is the no-history path: cluster a region of the library,
// seeded by any early plays when present.
func libraryClusters(
	ids []string,
	embeddings map[string][]float32,
	weights map[string]float64,
	taste map[string]db.TrackTaste,
	byID map[string]db.Track,
	features map[string]db.AudioFeatures,
	played []string,
	clusters, size int,
	used map[string]bool,
) []Generated {
	clusterPool := ids
	if len(played) > 0 {
		// Seeding alone cannot make a cluster follow listening; restricting
		// assignment to the neighbourhood of the plays can.
		clusterPool = listeningPool(ids, embeddings, played, size*2, max(clusters*size*4, 180))
	}
	assign, centroids := kmeans(clusterPool, embeddings, weights, played, clusters)
	members := make(map[int][]string, len(centroids))
	for _, id := range clusterPool {
		members[assign[id]] = append(members[assign[id]], id)
	}

	var out []Generated
	for c := range centroids {
		group := members[c]
		if len(group) < 3 {
			continue
		}
		ranked := rankBySimilarity(group, centroids[c], embeddings)
		pool := capPerArtist(ranked, byID)
		ordered := order(pool, size, func(id string) float64 {
			return similarity(embeddings[id], centroids[c])
		}, features, embeddings, taste)
		if len(ordered) == 0 {
			continue
		}
		ordered = narrativeOrder(ordered, features)
		name := pickName(ordered, byID, features, used)
		out = append(out, Generated{
			Kind:     "cluster",
			Key:      fmt.Sprintf("cluster-%d", len(out)+1),
			Name:     name,
			TrackIDs: ordered,
			Reason:   clusterReason(ordered, byID, false),
		})
	}
	return out
}

func keysOf(m map[string]db.TrackTaste) []string {
	out := make([]string, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// narrativeOrder turns a transition-optimised playlist into an energy arc:
// it opens at listening level, builds to a peak around two thirds, then cools
// down. Only swaps that lower the combined arc + transition cost are kept, so
// harmonic mixing survives the reshaping.
func narrativeOrder(ids []string, features map[string]db.AudioFeatures) []string {
	n := len(ids)
	if n < 8 {
		return ids
	}

	cands := make([]mix.Candidate, n)
	energy := make([]float64, n)
	for i, id := range ids {
		f := features[id]
		c := mix.Candidate{TrackID: id}
		if f.BPM != nil {
			c.BPM, c.HasBPM = *f.BPM, true
		}
		if f.Energy != nil {
			c.Energy, c.HasEnergy = *f.Energy, true
			energy[i] = *f.Energy
		} else {
			energy[i] = 0.5
		}
		c.Camelot = f.MusicalKey
		cands[i] = c
	}

	// Target energy: gentle rise, peak at ~65 %, gentle fall.
	target := func(i int) float64 {
		t := float64(i) / float64(n-1)
		return 0.35 + 0.35*math.Sin(math.Pi*math.Pow(t, 0.85))
	}

	arc := func(order []int) float64 {
		total := 0.0
		for i, idx := range order {
			total += math.Abs(energy[idx] - target(i))
			if i > 0 {
				c, _ := mix.TransitionCost(cands[order[i-1]], cands[idx])
				total += c
			}
		}
		return total
	}

	cur := make([]int, n)
	for i := range cur {
		cur[i] = i
	}
	best := arc(cur)

	const passes = 6
	for p := 0; p < passes; p++ {
		improved := false
		for i := 1; i < n-1; i++ {
			for j := i + 1; j < n; j++ {
				cur[i], cur[j] = cur[j], cur[i]
				if next := arc(cur); next < best-1e-9 {
					best = next
					improved = true
				} else {
					cur[i], cur[j] = cur[j], cur[i]
				}
			}
		}
		if !improved {
			break
		}
	}

	out := make([]string, n)
	for i, idx := range cur {
		out[i] = ids[idx]
	}
	return out
}

func artistKey(t db.Track) string {
	if t.ArtistID != "" {
		return t.ArtistID
	}
	return t.ArtistName
}

func artistSet(ids []string, byID map[string]db.Track) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		if a := artistKey(byID[id]); a != "" {
			out[a] = true
		}
	}
	return out
}

func minID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	m := ids[0]
	for _, id := range ids[1:] {
		if id < m {
			m = id
		}
	}
	return m
}

// seedReason names the artists a taste cluster was built from.
func seedReason(seeds []string, byID map[string]db.Track) string {
	var artists []string
	seen := map[string]bool{}
	for _, id := range seeds {
		name := byID[id].ArtistName
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		artists = append(artists, name)
		if len(artists) == 2 {
			break
		}
	}
	switch len(artists) {
	case 1:
		return fmt.Sprintf("Built around %s, which you have been playing.", artists[0])
	case 2:
		return fmt.Sprintf("Built around %s and %s, which you have been playing.", artists[0], artists[1])
	}
	return "Built from what you have been playing lately."
}

// suppressedSet holds tracks the listener has vetoed: two or more recent skips,
// or an explicit one-star rating. A playlist that keeps offering what you skip
// is how recommendation systems lose trust.
func suppressedSet(taste map[string]db.TrackTaste) map[string]bool {
	out := map[string]bool{}
	for id, t := range taste {
		if t.RecentSkips >= 2 || (t.Rating == 1 && !t.Starred) {
			out[id] = true
		}
	}
	return out
}

// clusterReason explains a cluster in one sentence. It describes the tracks
// the playlist actually contains, not a global seed set: every cluster gets its
// own artists. The anchor (genre/artist/mood) is the playlist name, so it is
// not repeated here.
func clusterReason(trackIDs []string, byID map[string]db.Track, fromListening bool) string {
	counts := map[string]int{}
	labels := map[string]string{}
	for _, id := range trackIDs {
		key := artistKey(byID[id])
		if key == "" {
			continue
		}
		counts[key]++
		labels[key] = byID[id].ArtistName
	}
	type entry struct {
		name string
		n    int
	}
	list := make([]entry, 0, len(counts))
	for key, n := range counts {
		list = append(list, entry{labels[key], n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})
	if len(list) > 2 {
		list = list[:2]
	}

	names := make([]string, len(list))
	for i, e := range list {
		names[i] = e.name
	}
	switch {
	case fromListening && len(names) == 1:
		return "Built around " + names[0] + ", which you have been playing."
	case fromListening && len(names) == 2:
		return "Built around " + names[0] + " and " + names[1] + ", which you have been playing."
	case len(names) == 1:
		return "A distinct region of your library, around " + names[0] + "."
	case len(names) == 2:
		return "A distinct region of your library, around " + names[0] + " and " + names[1] + "."
	}
	return "A distinct region of your library, chosen by sound."
}

// tasteSeeds returns the tracks the user has played, most recent first and
// capped at maxTasteSeeds, in id order. kmeans seeds from these so clusters are
// anchored in what is actually listened to; the cap keeps the O(tracks × seeds)
// neighbourhood scoring bounded for heavy listeners.
func tasteSeeds(taste map[string]db.TrackTaste, ids []string) []string {
	if len(taste) == 0 {
		return nil
	}
	type played struct {
		id string
		at int64
	}
	list := make([]played, 0, len(taste))
	for _, id := range ids {
		if t, ok := taste[id]; ok && t.Plays > 0 {
			list = append(list, played{id, t.LastPlayedAt})
		}
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].at != list[j].at {
			return list[i].at > list[j].at
		}
		return list[i].id < list[j].id
	})
	if len(list) > maxTasteSeeds {
		list = list[:maxTasteSeeds]
	}
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.id
	}
	sort.Strings(out)
	return out
}

// listeningPool returns the tracks around the user's plays: the nearest
// `perPlay` tracks of each played track, capped at `limit` by closeness.
//
// Clusters must be computed inside this pool. Clustering the whole library
// always surfaces its largest regions, so seeding alone cannot make a playlist
// follow listening. Rank rather than an absolute cosine is used because CLAP
// embeddings are anisotropic: "0.5" means different things in different parts
// of the space, while "among the 60 nearest songs" is directly interpretable.
// Discovery is Fresh Finds' job, not the clusters'.
func listeningPool(ids []string, vectors map[string][]float32, played []string, perPlay, limit int) []string {
	if len(played) == 0 {
		return ids
	}
	if perPlay < 1 {
		perPlay = 1
	}
	if limit < 1 {
		limit = 1
	}

	type scored struct {
		id string
		s  float64
	}
	best := make(map[string]float64, len(ids))
	nearest := make([]scored, 0, len(ids))
	for _, p := range played {
		nearest = nearest[:0]
		for _, id := range ids {
			if id == p {
				best[id] = 1
				continue
			}
			nearest = append(nearest, scored{id, similarity(vectors[id], vectors[p])})
		}
		sort.SliceStable(nearest, func(i, j int) bool {
			if nearest[i].s != nearest[j].s {
				return nearest[i].s > nearest[j].s
			}
			return nearest[i].id < nearest[j].id
		})
		for i := 0; i < perPlay && i < len(nearest); i++ {
			if nearest[i].s > best[nearest[i].id] {
				best[nearest[i].id] = nearest[i].s
			}
		}
	}

	list := make([]scored, 0, len(best))
	for id, sc := range best {
		list = append(list, scored{id, sc})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].s != list[j].s {
			return list[i].s > list[j].s
		}
		return list[i].id < list[j].id
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.id
	}
	sort.Strings(out)
	return out
}

// nextSeed draws one k-means++ seed from candidates.
func nextSeed(candidates []string, centroids [][]float32, vectors map[string][]float32, weights map[string]float64, rng *rand.Rand) (string, bool) {
	if len(candidates) == 0 {
		return "", false
	}
	if len(centroids) == 0 {
		return candidates[rng.Intn(len(candidates))], true
	}

	total := 0.0
	dists := make([]float64, len(candidates))
	for i, id := range candidates {
		best := math.Inf(1)
		for _, c := range centroids {
			if d := 1 - similarity(vectors[id], c); d < best {
				best = d
			}
		}
		dists[i] = best * best * weights[id]
		total += dists[i]
	}
	if total <= 0 {
		return "", false
	}
	r := rng.Float64() * total
	for i, d := range dists {
		r -= d
		if r <= 0 {
			return candidates[i], true
		}
	}
	return candidates[len(candidates)-1], true
}

func deleteID(ids []string, id string) []string {
	for i, v := range ids {
		if v == id {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}

// kmeans is deterministic for the same inputs: k-means++ seeded from a constant
// and the input size, with sorted ids.
func kmeans(ids []string, vectors map[string][]float32, weights map[string]float64, seedPool []string, k int) (map[string]int, [][]float32) {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	if k < 1 {
		k = 1
	}
	if k > len(sorted) {
		k = len(sorted)
	}

	rng := rand.New(rand.NewSource(int64(len(sorted))*7919 + 17))

	// Seeds start inside the user's listening history while that pool lasts,
	// then fall back to the whole library. k-means++ still enforces the D²
	// spread within whichever pool is in use, so two seeds never land on the
	// same song. This is what makes the playlists "based on listening" rather
	// than merely nudged by a weight against 2k unplayed tracks.
	pool := append([]string(nil), seedPool...)
	centroids := make([][]float32, 0, k)
	for len(centroids) < k {
		candidates := sorted
		if len(pool) > 0 {
			candidates = pool
		}
		id, ok := nextSeed(candidates, centroids, vectors, weights, rng)
		if !ok {
			if len(pool) > 0 {
				pool = nil // all seeds collapsed; use the library instead
				continue
			}
			break
		}
		centroids = append(centroids, unit(vectors[id]))
		if len(pool) > 0 {
			pool = deleteID(pool, id)
		}
	}

	assign := make(map[string]int, len(sorted))
	const iterations = 24
	for iter := 0; iter < iterations; iter++ {
		for _, id := range sorted {
			best, bestSim := 0, math.Inf(-1)
			for c, centroid := range centroids {
				if s := similarity(vectors[id], centroid); s > bestSim {
					best, bestSim = c, s
				}
			}
			assign[id] = best
		}

		sums := make([][]float64, len(centroids))
		counts := make([]float64, len(centroids))
		for i := range sums {
			sums[i] = make([]float64, len(centroids[0]))
		}
		for _, id := range sorted {
			c := assign[id]
			w := weights[id]
			counts[c] += w
			for i, v := range vectors[id] {
				sums[c][i] += float64(v) * w
			}
		}
		for c := range centroids {
			if counts[c] <= 0 {
				continue
			}
			next := make([]float32, len(centroids[c]))
			for i := range sums[c] {
				next[i] = float32(sums[c][i] / counts[c])
			}
			centroids[c] = unit(next)
		}
	}
	return assign, centroids
}

// ------------------------------------------------------------------ helpers

func unit(v []float32) []float32 {
	out := make([]float32, len(v))
	var norm float64
	for i, x := range v {
		out[i] = x
		norm += float64(x) * float64(x)
	}
	if norm <= 0 {
		return out
	}
	norm = math.Sqrt(norm)
	for i := range out {
		out[i] = float32(float64(out[i]) / norm)
	}
	return out
}

// similarity maps cosine to 0..1.
func similarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	return (dot + 1) / 2
}

// rankBySimilarity sorts ids by similarity to a centroid, descending.
// Similarity is computed once per id, not inside the comparator: the old shape
// repeated a 512-d dot product O(N log N) times.
func rankBySimilarity(ids []string, centroid []float32, vectors map[string][]float32) []string {
	type scored struct {
		id string
		s  float64
	}
	list := make([]scored, len(ids))
	for i, id := range ids {
		list[i] = scored{id: id, s: similarity(vectors[id], centroid)}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].s != list[j].s {
			return list[i].s > list[j].s
		}
		return list[i].id < list[j].id
	})
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i].id
	}
	return out
}

// capPerArtist keeps playlists from being dominated by one artist, but only
// when there is enough variety to afford it. A genre carried by one or two
// artists (a niche tag) must not be starved down to three tracks.
func capPerArtist(ranked []string, byID map[string]db.Track) []string {
	distinct := map[string]bool{}
	for _, id := range ranked {
		key := byID[id].ArtistID
		if key == "" {
			key = byID[id].ArtistName
		}
		distinct[key] = true
	}
	if len(distinct) < 4 {
		return ranked
	}

	seen := map[string]int{}
	out := make([]string, 0, len(ranked))
	for _, id := range ranked {
		artist := byID[id].ArtistID
		if artist == "" {
			artist = byID[id].ArtistName
		}
		if seen[artist] >= maxPerArtist {
			continue
		}
		seen[artist]++
		out = append(out, id)
	}
	return out
}

// clusterName anchors a playlist to something the listener can recognise: the
// artist that dominates the plays behind it, a genre, a tag pair, or its
// tempo/energy shape. `used` keeps names unique across the generated set.
func clusterName(trackIDs, seeds []string, byID map[string]db.Track, features map[string]db.AudioFeatures, used map[string]bool) string {
	if name, ok := seedArtistName(trackIDs, seeds, byID, used); ok {
		return name
	}
	return pickName(trackIDs, byID, features, used)
}

// seedArtistName names a taste cluster after the artist that dominates the
// tracks the listener played into it. Track-level naming cannot see this:
// capPerArtist limits any artist to three songs in a 30-track list, so a 20 %
// share is unreachable even when the cluster was seeded entirely by one
// artist. Two in five seeds is an artist phase, not a stray feature. The
// artist must also appear in the playlist itself: a name may not describe
// tracks that were filtered out of the result.
func seedArtistName(trackIDs, seeds []string, byID map[string]db.Track, used map[string]bool) (string, bool) {
	if len(seeds) < 4 {
		return "", false
	}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, id := range seeds {
		t := byID[id]
		key := artistKey(t)
		if key == "" {
			continue
		}
		counts[key]++
		labels[key] = t.ArtistName
	}
	bestKey, best := "", 0
	for key, n := range counts {
		if n > best || (n == best && key < bestKey) {
			bestKey, best = key, n
		}
	}
	if bestKey == "" || best*10 < len(seeds)*4 {
		return "", false
	}
	present := false
	for _, id := range trackIDs {
		if artistKey(byID[id]) == bestKey {
			present = true
			break
		}
	}
	if !present {
		return "", false
	}
	name := "For You · " + labels[bestKey]
	if used[strings.ToLower(name)] {
		return "", false
	}
	used[strings.ToLower(name)] = true
	return name, true
}

// pickName names a playlist honestly, from the tracks it actually contains.
//
//  1. a genre covering >= 25% of the tracks;
//  2. otherwise an artist covering >= 20% (a playlist can *be* one artist);
//  3. otherwise a tag pair covering a quarter together;
//  4. otherwise a tempo/energy label ("Soft Downtempo", "Driving Uptempo").
//
// Names are unique across the generated set. Labelling a mostly-untagged
// playlist after three tracks is how "For You · Pop 2" happened.
func pickName(trackIDs []string, byID map[string]db.Track, features map[string]db.AudioFeatures, used map[string]bool) string {
	total := len(trackIDs)
	if total == 0 {
		return "For You · Assorted"
	}

	genres := map[string]int{}
	artists := map[string]int{}
	artistLabel := map[string]string{}
	for _, id := range trackIDs {
		t := byID[id]
		for _, g := range splitGenres(t.Genre) {
			genres[g]++
		}
		key := t.ArtistID
		if key == "" {
			key = t.ArtistName
		}
		if key != "" {
			artists[key]++
			artistLabel[key] = t.ArtistName
		}
	}

	if name, ok := bestCandidate(genres, total, 4, used); ok {
		return name
	}
	if name, ok := bestCandidate(artistLabelOf(artists, artistLabel), total, 5, used); ok {
		return name
	}
	// Two tags that together describe a quarter of the playlist beat a mood
	// label that describes all of them vaguely: "Pop & K-Pop" is both true and
	// distinguishable from the other clusters, which is what "Uptempo 2" is not.
	if name, ok := bestPair(genres, total, used); ok {
		return name
	}

	return qualifyMood("For You · "+moodName(trackIDs, features), artists, artistLabel, used)
}

// qualifyMood hands out a tempo/energy name. When it is already taken it
// qualifies the name with the artist the playlist leans on ("Driving Uptempo ·
// Ado") instead of numbering it. A library can be uniformly uptempo, in which
// case several clusters reach this branch; "Driving Uptempo 3" then says
// nothing about what makes the playlist different.
func qualifyMood(base string, artists map[string]int, artistLabel map[string]string, used map[string]bool) string {
	if !used[strings.ToLower(base)] {
		used[strings.ToLower(base)] = true
		return base
	}

	type entry struct {
		name string
		n    int
	}
	list := make([]entry, 0, len(artists))
	for key, n := range artists {
		if name := artistLabel[key]; name != "" {
			list = append(list, entry{name, n})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})
	for i, e := range list {
		if i == 3 {
			break
		}
		name := base + " · " + e.name
		if !used[strings.ToLower(name)] {
			used[strings.ToLower(name)] = true
			return name
		}
	}

	name := base
	for i := 2; used[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	used[strings.ToLower(name)] = true
	return name
}

func artistLabelOf(counts map[string]int, labels map[string]string) map[string]int {
	out := make(map[string]int, len(counts))
	for key, n := range counts {
		out[labels[key]] += n
	}
	return out
}

// bestCandidate picks the highest-coverage label that reaches `divisor`
// (1/divisor of the playlist) and is not already used.
func bestCandidate(counts map[string]int, total, divisor int, used map[string]bool) (string, bool) {
	type entry struct {
		name string
		n    int
	}
	list := make([]entry, 0, len(counts))
	for name, n := range counts {
		list = append(list, entry{name, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})
	for _, e := range list {
		if e.n*divisor < total {
			break
		}
		name := "For You · " + e.name
		key := strings.ToLower(name)
		if used[key] {
			continue
		}
		used[key] = true
		return name, true
	}
	return "", false
}

// bestPair names a playlist after its two most common tags when, together, they
// cover a quarter of it. Both tags must appear at least twice so the name is not
// built from a single stray track.
func bestPair(counts map[string]int, total int, used map[string]bool) (string, bool) {
	type entry struct {
		name string
		n    int
	}
	list := make([]entry, 0, len(counts))
	for name, n := range counts {
		if n >= 2 {
			list = append(list, entry{name, n})
		}
	}
	if len(list) < 2 {
		return "", false
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})

	a, b := list[0], list[1]
	if (a.n+b.n)*4 < total {
		return "", false
	}
	// Canonical order: the same two tags must always produce the same label,
	// otherwise two clusters differ only by "Pop & K-Pop" / "K-Pop & Pop" and
	// look like duplicates in the playlist drawer.
	if a.name > b.name {
		a, b = b, a
	}
	name := "For You · " + a.name + " & " + b.name
	key := strings.ToLower(name)
	if used[key] {
		return "", false
	}
	used[key] = true
	return name, true
}

// moodName derives a short label from the playlist's own audio features.
func moodName(trackIDs []string, features map[string]db.AudioFeatures) string {
	var energy, brightness, bpm, n float64
	for _, id := range trackIDs {
		f := features[id]
		if f.Energy != nil {
			energy += *f.Energy
			n++
		}
		if f.Brightness != nil {
			brightness += *f.Brightness
		}
		if f.BPM != nil {
			bpm += *f.BPM
		}
	}
	if n == 0 {
		return "Assorted"
	}
	energy /= n
	brightness /= n
	bpm /= n

	tempo := "Midtempo"
	switch {
	case bpm > 0 && bpm < 95:
		tempo = "Downtempo"
	case bpm > 135:
		tempo = "Uptempo"
	}

	switch {
	case energy < 0.4:
		return "Soft " + tempo
	case energy > 0.65:
		return "Driving " + tempo
	case brightness > 0.7:
		return "Bright " + tempo
	default:
		return tempo
	}
}

// splitGenres handles multi-valued genre tags, preserving display case.
func splitGenres(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == '/' || r == ','
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || strings.EqualFold(f, "unknown") || seen[strings.ToLower(f)] {
			continue
		}
		seen[strings.ToLower(f)] = true
		out = append(out, f)
	}
	return out
}

// tasteWeight is how strongly a track pulls on its cluster centroid.
//
// Unplayed tracks still participate (1.0); completed tracks pull harder, skipped
// ones much less. Position-less plays (scrobble-only clients) are weakly
// positive rather than ignored.
func tasteWeight(t db.TrackTaste, now time.Time) float64 {
	if t.Plays == 0 {
		return 1.0
	}
	if t.RecentSkips > 0 {
		return 0.5
	}
	w := 1.5
	if t.HasCompletion {
		w = 1.0 + 2.0*clamp01(t.AvgCompletion)
	}
	if w > 3.0 {
		w = 3.0
	}
	if t.Starred || t.Rating >= 4 {
		w += 0.75
	}
	return w * recencyFactor(t.LastPlayedAt, now)
}

// recencyFactor decays a play's influence with a two-week half-life: what you
// listened to last night should shape the playlists more than what you played a
// season ago. It never reaches zero, so old favourites remain discoverable.
func recencyFactor(lastPlayedAt int64, now time.Time) float64 {
	if lastPlayedAt == 0 {
		return 1
	}
	days := now.Sub(time.Unix(lastPlayedAt, 0)).Hours() / 24
	if days < 0 {
		days = 0
	}
	f := math.Exp(-days / 14)
	if f < 0.15 {
		return 0.15
	}
	return f
}

// tasteCentroid is the completion-weighted centre of what the user finishes.
func tasteCentroid(taste map[string]db.TrackTaste, vectors map[string][]float32) ([]float32, bool) {
	dim := 0
	for id := range taste {
		if v := vectors[id]; len(v) > 0 {
			dim = len(v)
			break
		}
	}
	if dim == 0 {
		return nil, false
	}

	sum := make([]float64, dim)
	total := 0.0
	for id, t := range taste {
		v := vectors[id]
		if len(v) != dim {
			continue
		}
		// Completing a track matters; skipping it does not. When the client
		// sends no position, a play is still positive evidence at half weight.
		w := 0.5
		if t.HasCompletion {
			w = math.Max(t.AvgCompletion, 0.15) * (1 - 0.5*math.Min(float64(t.Skips), 1))
		}
		if t.Plays > 1 {
			w *= 1 + 0.1*float64(t.Plays-1)
		}
		if w <= 0 {
			continue
		}
		for i, x := range v {
			sum[i] += float64(x) * w
		}
		total += w
	}
	if total <= 0 {
		return nil, false
	}
	out := make([]float32, dim)
	for i := range sum {
		out[i] = float32(sum[i] / total)
	}
	return unit(out), true
}

// order uses the mix engine so a generated playlist is listenable: harmonic and
// tempo transitions, not alphabetical.
func order(ids []string, size int, prior func(string) float64, features map[string]db.AudioFeatures, vectors map[string][]float32, taste map[string]db.TrackTaste) []string {
	pool := make([]mix.Candidate, 0, len(ids))
	for _, id := range ids {
		v := vectors[id]
		if len(v) == 0 {
			continue
		}
		f := features[id]
		p := clamp01(prior(id))
		// A starred track (or a 4-5 star rating) is an explicit statement of
		// preference that should outrank an inferred cosine.
		if t := taste[id]; t.Starred || t.Rating >= 4 {
			p = math.Min(1, p+0.12)
		}
		c := mix.Candidate{TrackID: id, Vector: v, Prior: p}
		if f.BPM != nil {
			c.BPM, c.HasBPM = *f.BPM, true
		}
		if f.Energy != nil {
			c.Energy, c.HasEnergy = *f.Energy, true
		}
		c.Camelot = f.MusicalKey
		pool = append(pool, c)
	}
	steps := mix.Build(pool, mix.Params{Count: size, Diversity: 0.25, MaxCandidates: 400})
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.TrackID)
	}
	return out
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
