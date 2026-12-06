package opensubsonic

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"soncore/internal/db"
	"soncore/internal/explore"
)

// The acoustic map is expensive to compute (two power iterations over every
// vector, plus a k-means pass), so the result is cached per space. The TTL is
// short enough that a scan shows up on the map within a coffee break, and
// `?refresh=1` forces it.
const exploreTTL = 15 * time.Minute

type exploreEntry struct {
	space     string
	points    []explore.Point
	total     int
	plotted   int
	explained explore.Explained
	axes      explore.Axes
	clusters  []explore.Cluster
	expires   time.Time
}

type explorePayload struct {
	Space       string            `json:"space"`
	Points      []explore.Point   `json:"points"`
	Total       int               `json:"total"`
	Plotted     int               `json:"plotted"`
	GeneratedAt int64             `json:"generatedAt"`
	Cached      bool              `json:"cached"`
	Explained   explore.Explained `json:"explained"`
	Axes        explore.Axes      `json:"axes"`
	Clusters    []explore.Cluster `json:"clusters"`
}

// apiExplore returns the two-dimensional projection of the library.
//
// `space=embedding` uses the CLAP vectors, `space=acoustic` the hand-crafted
// descriptors; the default picks the embedding space when any track has one.
// `refresh=1` bypasses the cache.
func (h *Handler) apiExplore(w http.ResponseWriter, r *http.Request) {
	requested := r.URL.Query().Get("space")
	refresh := r.URL.Query().Get("refresh") == "1"

	ctx := r.Context()

	// Pick the space with a cheap COUNT, before deserialising a single vector.
	space := requested
	if space != "acoustic" && space != "embedding" {
		space = "acoustic"
		if n, err := h.DB.CountTrackEmbeddings(ctx); err == nil && n > 0 {
			space = "embedding"
		}
	}

	// The cache answers most requests; looking it up first avoids loading the
	// entire vector store (hundreds of MB at scale) for a hit.
	if !refresh {
		if cached, ok := h.exploreLookup(space); ok {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	// Serialise cache-miss projections: concurrent refreshes used to each
	// allocate the full centred/deflated matrices and could OOM the N150.
	h.exploreBuild.Lock()
	defer h.exploreBuild.Unlock()
	if !refresh {
		if cached, ok := h.exploreLookup(space); ok {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	var vectors map[string][]float32
	var err error
	if space == "embedding" {
		vectors, err = h.DB.AllTrackEmbeddings(ctx)
		if err == nil && len(vectors) == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "no embeddings on this server; use space=acoustic",
			})
			return
		}
	} else {
		vectors, err = h.DB.AllTrackVectors(ctx)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	tracks, features, err := h.DB.TracksWithFeatures(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	inputs := make([]explore.Input, 0, len(tracks))
	for _, t := range tracks {
		vec, ok := vectors[t.ID]
		if !ok || len(vec) == 0 {
			continue
		}
		in := explore.Input{
			ID:      t.ID,
			Vector:  vec,
			Title:   t.Title,
			Artist:  t.ArtistName,
			AlbumID: t.AlbumID,
			Genre:   t.Genre,
		}
		if f, ok := features[t.ID]; ok {
			in.Key = f.MusicalKey
			in.Energy = f.Energy
			in.BPM = f.BPM
			in.Brightness = f.Brightness
			in.Acousticness = f.Acousticness
			in.VocalPresence = f.VocalPresence
			in.Loudness = f.LUFSIntegrated
		}
		inputs = append(inputs, in)
	}

	if err := ctx.Err(); err != nil {
		return
	}
	start := time.Now()
	result, err := explore.ProjectContext(ctx, inputs)
	if err != nil {
		return
	}
	h.Log.Info("explore projection", "space", space, "points", len(result.Points),
		"candidates", len(inputs), "clusters", len(result.Clusters),
		"pc1", result.Explained.X, "pc2", result.Explained.Y,
		"took", time.Since(start).Round(time.Millisecond))

	payload := explorePayload{
		Space:       space,
		Points:      result.Points,
		Total:       len(tracks),
		Plotted:     len(result.Points),
		GeneratedAt: time.Now().Unix(),
		Cached:      false,
		Explained:   result.Explained,
		Axes:        result.Axes,
		Clusters:    result.Clusters,
	}
	h.exploreStore(space, payload)
	writeJSON(w, http.StatusOK, payload)
}

// apiExploreNeighbours returns the nearest tracks in the same vector space as
// the map. The OpenSubsonic endpoint prefers embeddings whenever a track has
// one, which would paint CLAP neighbours onto an acoustic map; this one takes
// the space explicitly.
func (h *Handler) apiExploreNeighbours(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id is required"})
		return
	}
	space := spaceEmbedding
	if r.URL.Query().Get("space") == "acoustic" {
		space = spaceAcoustic
	}
	count := 24
	if raw := r.URL.Query().Get("count"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			count = n
		}
	}
	if count < 1 {
		count = 1
	}
	if count > maxSonicCount {
		count = maxSonicCount
	}

	ctx := r.Context()
	var (
		seed db.VectorBlob
		hits []db.VectorHit
		err  error
	)
	if space == spaceEmbedding {
		seed, err = h.DB.TrackEmbedding(ctx, id)
		if err == nil {
			hits, err = h.DB.SimilarTracksByEmbedding(ctx, seed, count+1)
		}
	} else {
		seed, err = h.DB.TrackVector(ctx, id)
		if err == nil {
			hits, err = h.DB.SimilarTracks(ctx, seed, count+1)
		}
	}
	if errors.Is(err, db.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"ids": []string{}})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	ids := make([]string, 0, len(hits))
	seen := map[string]bool{id: true}
	for _, hit := range hits {
		if seen[hit.TrackID] {
			continue
		}
		seen[hit.TrackID] = true
		ids = append(ids, hit.TrackID)
		if len(ids) == count {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ids": ids})
}

func (h *Handler) exploreLookup(key string) (explorePayload, bool) {
	h.exploreMu.Lock()
	defer h.exploreMu.Unlock()
	entry, ok := h.exploreCache[key]
	if !ok || time.Now().After(entry.expires) {
		return explorePayload{}, false
	}
	return explorePayload{
		Space:       entry.space,
		Points:      entry.points,
		Total:       entry.total,
		Plotted:     entry.plotted,
		GeneratedAt: entry.expires.Add(-exploreTTL).Unix(),
		Cached:      true,
		Explained:   entry.explained,
		Axes:        entry.axes,
		Clusters:    entry.clusters,
	}, true
}

func (h *Handler) exploreStore(key string, payload explorePayload) {
	h.exploreMu.Lock()
	defer h.exploreMu.Unlock()
	if h.exploreCache == nil {
		h.exploreCache = make(map[string]exploreEntry)
	}
	h.exploreCache[key] = exploreEntry{
		space:     payload.Space,
		points:    payload.Points,
		total:     payload.Total,
		plotted:   payload.Plotted,
		explained: payload.Explained,
		axes:      payload.Axes,
		clusters:  payload.Clusters,
		expires:   time.Now().Add(exploreTTL),
	}
}

// exploreInvalidate drops the cache when the library changes underneath it.
func (h *Handler) exploreInvalidate() {
	h.exploreMu.Lock()
	h.exploreCache = nil
	h.exploreMu.Unlock()
}
