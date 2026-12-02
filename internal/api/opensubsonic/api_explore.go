package opensubsonic

import (
	"net/http"
	"time"

	"soncore/internal/explore"
)

// The acoustic map is expensive to compute (two power iterations over every
// vector), so the result is cached per space. The TTL is short enough that a
// scan shows up on the map within a coffee break, and `?refresh=1` forces it.
const exploreTTL = 15 * time.Minute

type exploreEntry struct {
	space   string
	points  []explore.Point
	total   int
	plotted int
	expires time.Time
}

type explorePayload struct {
	Space       string          `json:"space"`
	Points      []explore.Point `json:"points"`
	Total       int             `json:"total"`
	Plotted     int             `json:"plotted"`
	GeneratedAt int64           `json:"generatedAt"`
	Cached      bool            `json:"cached"`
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

	// Pick the space. A quick vector count decides the default so an install
	// without a CLAP model still gets a map.
	embeddings, err := h.DB.AllTrackEmbeddings(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	acoustic, err := h.DB.AllTrackVectors(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	space := requested
	if space != "acoustic" && space != "embedding" {
		space = "acoustic"
		if len(embeddings) > 0 {
			space = "embedding"
		}
	}
	vectors := acoustic
	if space == "embedding" {
		if len(embeddings) == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "no embeddings on this server; use space=acoustic",
			})
			return
		}
		vectors = embeddings
	}

	key := space
	if !refresh {
		if cached, ok := h.exploreLookup(key); ok {
			writeJSON(w, http.StatusOK, cached)
			return
		}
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
		}
		inputs = append(inputs, in)
	}

	start := time.Now()
	points := explore.Project(inputs)
	h.Log.Info("explore projection", "space", space, "points", len(points),
		"candidates", len(inputs), "took", time.Since(start).Round(time.Millisecond))

	payload := explorePayload{
		Space:       space,
		Points:      points,
		Total:       len(tracks),
		Plotted:     len(points),
		GeneratedAt: time.Now().Unix(),
		Cached:      false,
	}
	h.exploreStore(key, payload)
	writeJSON(w, http.StatusOK, payload)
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
	}, true
}

func (h *Handler) exploreStore(key string, payload explorePayload) {
	h.exploreMu.Lock()
	defer h.exploreMu.Unlock()
	if h.exploreCache == nil {
		h.exploreCache = make(map[string]exploreEntry)
	}
	h.exploreCache[key] = exploreEntry{
		space:   payload.Space,
		points:  payload.Points,
		total:   payload.Total,
		plotted: payload.Plotted,
		expires: time.Now().Add(exploreTTL),
	}
}

// exploreInvalidate drops the cache when the library changes underneath it.
func (h *Handler) exploreInvalidate() {
	h.exploreMu.Lock()
	h.exploreCache = nil
	h.exploreMu.Unlock()
}
