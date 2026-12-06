package opensubsonic

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"soncore/internal/db"
	"soncore/internal/mix"
	"soncore/internal/vibe"
)

// mixInput is the editable surface of a smart mix.
type mixInput struct {
	Name string `json:"name"`
	// PromptText is a pointer so a PATCH that omits it keeps the stored prompt.
	// A plain string decodes an absent field to "", which silently wiped the
	// prompt every time the editor saved a name or a filter.
	PromptText          *string  `json:"promptText"`
	SeedArtistIDs       []string `json:"seedArtistIds"`
	IncludeArtistIDs    []string `json:"includeArtistIds"`
	EnergyMin           *float64 `json:"energyMin"`
	EnergyMax           *float64 `json:"energyMax"`
	BPMMin              *float64 `json:"bpmMin"`
	BPMMax              *float64 `json:"bpmMax"`
	DiversityFactor     *float64 `json:"diversityFactor"`
	RefreshIntervalMins *int     `json:"refreshIntervalMins"`
	// ClearFilters explicitly removes every numeric filter. A partial PATCH
	// that only renames a mix must preserve the stored ranges.
	ClearFilters *bool `json:"clearFilters"`
}

type mixStepJSON struct {
	Track       apiTrack `json:"track"`
	Relevance   float64  `json:"relevance"`
	Transition  float64  `json:"transition"`
	KeyRelation string   `json:"keyRelation,omitempty"`
	BPMDelta    float64  `json:"bpmDelta,omitempty"`
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return false
	}
	return true
}

func (h *Handler) apiListMixes(w http.ResponseWriter, r *http.Request) {
	mixes, err := h.DB.ListMixes(r.Context(), userID(r.Context()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if mixes == nil {
		mixes = []db.Mix{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"mixes": mixes})
}

func (h *Handler) apiCreateMix(w http.ResponseWriter, r *http.Request) {
	var in mixInput
	if !decodeJSONBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}

	m := db.Mix{
		ID:                  db.NewID("m"),
		UserID:              userID(r.Context()),
		Name:                strings.TrimSpace(in.Name),
		PromptText:          derefString(in.PromptText, ""),
		SeedArtistIDs:       in.SeedArtistIDs,
		IncludeArtistIDs:    in.IncludeArtistIDs,
		EnergyMin:           in.EnergyMin,
		EnergyMax:           in.EnergyMax,
		BPMMin:              in.BPMMin,
		BPMMax:              in.BPMMax,
		DiversityFactor:     deref(in.DiversityFactor, 0.45),
		RefreshIntervalMins: derefInt(in.RefreshIntervalMins, 0),
	}
	if err := h.DB.CreateMix(r.Context(), m); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"mix": m})
}

// apiGetMix returns the mix definition plus a freshly generated track list.
func (h *Handler) apiGetMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	m, err := h.DB.GetMix(ctx, id, userID(ctx))
	if err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "mix not found"})
		return
	}

	limit := queryInt(r, "count", 20, 100)
	steps, space, err := h.mixSteps(ctx, *m, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	playlistID := ""
	if pid, err := h.DB.MixPlaylistID(ctx, m.ID); err == nil {
		playlistID = pid
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mix":        m,
		"space":      space,
		"tracks":     steps,
		"total":      len(steps),
		"playlistId": playlistID,
	})
}

func (h *Handler) apiUpdateMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	existing, err := h.DB.GetMix(ctx, id, userID(ctx))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mix not found"})
		return
	}

	var in mixInput
	if !decodeJSONBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) != "" {
		existing.Name = strings.TrimSpace(in.Name)
	}
	if in.PromptText != nil {
		existing.PromptText = *in.PromptText
	}
	if in.SeedArtistIDs != nil {
		existing.SeedArtistIDs = in.SeedArtistIDs
	}
	if in.IncludeArtistIDs != nil {
		existing.IncludeArtistIDs = in.IncludeArtistIDs
	}
	if in.ClearFilters != nil && *in.ClearFilters {
		existing.EnergyMin, existing.EnergyMax = nil, nil
		existing.BPMMin, existing.BPMMax = nil, nil
	}
	if in.EnergyMin != nil {
		existing.EnergyMin = in.EnergyMin
	}
	if in.EnergyMax != nil {
		existing.EnergyMax = in.EnergyMax
	}
	if in.BPMMin != nil {
		existing.BPMMin = in.BPMMin
	}
	if in.BPMMax != nil {
		existing.BPMMax = in.BPMMax
	}
	if in.DiversityFactor != nil {
		existing.DiversityFactor = *in.DiversityFactor
	}
	if in.RefreshIntervalMins != nil {
		existing.RefreshIntervalMins = *in.RefreshIntervalMins
	}

	if err := h.DB.UpdateMix(ctx, *existing); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mix": existing})
}

func (h *Handler) apiDeleteMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.DB.DeleteMix(r.Context(), id, userID(r.Context())); err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "mix not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// apiVibeQuery resolves a free-form prompt through the hybrid retriever.
//
// No numeric filtering happens here: lexical matches, library clusters and the
// CLAP text tower are fused, then the mix engine only orders the result. A
// prompt that matches nothing is reported honestly (`unmatched`) instead of
// pretending a BPM threshold understood it.
func (h *Handler) apiVibeQuery(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prompt string `json:"prompt"`
		Count  int    `json:"count"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	prompt := strings.TrimSpace(body.Prompt)
	if prompt == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "prompt is required"})
		return
	}
	count := body.Count
	if count <= 0 || count > 100 {
		count = 20
	}

	searcher := &vibe.Searcher{DB: h.DB, EmbedText: h.EmbedText}
	res, err := searcher.Search(r.Context(), prompt, vibe.Options{Count: count})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	steps := h.stepsToJSON(r.Context(), res.Steps)

	seedIDs := make([]string, 0, len(res.Artists))
	for _, a := range res.Artists {
		seedIDs = append(seedIDs, a.ID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"prompt":         prompt,
		"seedArtistIds":  seedIDs,
		"matchedArtists": res.Artists,
		"applied":        res.Applied,
		"unmatched":      !res.Matched,
		"space":          res.Space,
		"diversity":      res.Diversity,
		"tracks":         steps,
	})
}

func deref(v *float64, def float64) float64 {
	if v == nil {
		return def
	}
	return *v
}

func derefString(v *string, def string) string {
	if v == nil {
		return def
	}
	return *v
}

func derefInt(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}

// generateMix loads the candidate pool and runs the engine for a *saved* mix.
// Unlike the prompt path, these parameters are explicit user configuration, so
// BPM/energy ranges here are intentional filters.
func (h *Handler) generateMix(ctx context.Context, m db.Mix, count int) ([]mixStepJSON, string, error) {
	tracks, features, err := h.DB.TracksWithFeatures(ctx)
	if err != nil {
		return nil, "", err
	}

	embeddings, err := h.DB.AllTrackEmbeddings(ctx)
	if err != nil {
		return nil, "", err
	}
	acoustic, err := h.DB.AllTrackVectors(ctx)
	if err != nil {
		return nil, "", err
	}
	space := "embedding"
	if len(embeddings) == 0 {
		space = "acoustic"
	}

	allowedArtists := make(map[string]bool, len(m.IncludeArtistIDs))
	for _, id := range m.IncludeArtistIDs {
		allowedArtists[id] = true
	}
	seedArtists := make(map[string]bool, len(m.SeedArtistIDs))
	for _, id := range m.SeedArtistIDs {
		seedArtists[id] = true
	}

	pool := make([]mix.Candidate, 0, len(tracks))
	byID := make(map[string]db.Track, len(tracks))
	var seeds []string
	seedCount := make(map[string]int)

	for _, t := range tracks {
		if len(allowedArtists) > 0 && !allowedArtists[t.ArtistID] && !seedArtists[t.ArtistID] {
			continue
		}
		// One space for the whole pool. Mixing 512-d CLAP vectors with 22-d
		// acoustic descriptors made every fallback track score 0 (length
		// mismatch) and effectively random.
		var vec []float32
		if space == "embedding" {
			vec = embeddings[t.ID]
		} else {
			vec = acoustic[t.ID]
		}
		if len(vec) == 0 {
			continue
		}
		f := features[t.ID]

		c := mix.Candidate{
			TrackID:  t.ID,
			AlbumID:  t.AlbumID,
			ArtistID: t.ArtistID,
			Vector:   vec,
			Prior:    prior(t),
		}
		if f.BPM != nil {
			c.BPM, c.HasBPM = *f.BPM, true
		}
		if f.Energy != nil {
			c.Energy, c.HasEnergy = *f.Energy, true
		}
		c.Camelot = f.MusicalKey

		pool = append(pool, c)
		byID[t.ID] = t

		if seedArtists[t.ArtistID] && seedCount[t.ArtistID] < 3 {
			seeds = append(seeds, t.ID)
			seedCount[t.ArtistID]++
		}
	}

	params := mix.Params{
		Count:         count,
		Diversity:     m.DiversityFactor,
		SeedTracks:    seeds,
		MinBPM:        m.BPMMin,
		MaxBPM:        m.BPMMax,
		MinEnergy:     m.EnergyMin,
		MaxEnergy:     m.EnergyMax,
		MaxCandidates: 800,
	}

	steps := mix.Build(pool, params)
	out := make([]mixStepJSON, 0, len(steps))
	for _, s := range steps {
		t, ok := byID[s.TrackID]
		if !ok {
			continue
		}
		f := features[t.ID]
		out = append(out, mixStepJSON{
			Track:       telemetryTrack(t, &f),
			Relevance:   s.Relevance,
			Transition:  s.Transition,
			KeyRelation: s.KeyRelation,
			BPMDelta:    s.BPMDelta,
		})
	}
	return out, space, nil
}

// prior is a small relevance floor for mixes without seeds: tracks that have
// been played and completed rank slightly higher.
func prior(t db.Track) float64 {
	if t.PlayCount <= 0 {
		return 0.4
	}
	p := 0.4 + float64(t.PlayCount)/50.0
	if p > 0.9 {
		p = 0.9
	}
	return p
}

// stepsToJSON materialises full track rows (with telemetry) for mix steps.
func (h *Handler) stepsToJSON(ctx context.Context, steps []mix.Step) []mixStepJSON {
	out := make([]mixStepJSON, 0, len(steps))
	for _, s := range steps {
		t, err := h.DB.GetTrack(ctx, s.TrackID)
		if err != nil {
			continue
		}
		out = append(out, mixStepJSON{
			Track:       telemetryTrack(*t, featuresOf(ctx, h, s.TrackID)),
			Relevance:   s.Relevance,
			Transition:  s.Transition,
			KeyRelation: s.KeyRelation,
			BPMDelta:    s.BPMDelta,
		})
	}
	return out
}

// mixSteps regenerates a saved mix.
//
// A mix created from a prompt must regenerate through the *same* hybrid
// retriever that produced the preview; using a different algorithm is why saved
// mixes used to contain different songs. Only prompt-less mixes fall back to
// the seed-artist generator.
func (h *Handler) mixSteps(ctx context.Context, m db.Mix, count int) ([]mixStepJSON, string, error) {
	if strings.TrimSpace(m.PromptText) != "" {
		res, err := (&vibe.Searcher{DB: h.DB, EmbedText: h.EmbedText}).Search(ctx, m.PromptText, vibe.Options{
			Count:     count,
			Diversity: &m.DiversityFactor,
			MinBPM:    m.BPMMin,
			MaxBPM:    m.BPMMax,
			MinEnergy: m.EnergyMin,
			MaxEnergy: m.EnergyMax,
		})
		if err != nil {
			return nil, "", err
		}
		return h.stepsToJSON(ctx, res.Steps), res.Space, nil
	}
	return h.generateMix(ctx, m, count)
}

// apiPublishMix materialises a mix into a real Subsonic playlist.
func (h *Handler) apiPublishMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	m, err := h.DB.GetMix(ctx, id, userID(ctx))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mix not found"})
		return
	}

	steps, _, err := h.mixSteps(ctx, *m, 20)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if len(steps) == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "mix produced no tracks"})
		return
	}

	owner := m.UserID
	if owner == "" {
		owner = userID(ctx)
	}
	ids := make([]string, 0, len(steps))
	for _, s := range steps {
		ids = append(ids, s.Track.ID)
	}

	playlistID, err := h.DB.PublishMixPlaylist(ctx, m.ID, owner, m.Name, "Soncore smart mix", ids)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"playlistId": playlistID,
		"name":       m.Name,
		"trackCount": len(ids),
	})
}

// apiUnpublishMix removes the playlist a mix was published as.
func (h *Handler) apiUnpublishMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.DB.DeleteMixPlaylist(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "mix is not published"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// apiRefreshMix regenerates a published mix in place.
func (h *Handler) apiRefreshMix(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	n, err := h.refreshMix(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"refreshed": true, "trackCount": n})
}

// refreshMix regenerates the tracks of a published mix and rewrites the
// playlist. It is used by the manual endpoint and by the background refresher.
func (h *Handler) refreshMix(ctx context.Context, mixID string) (int, error) {
	m, err := h.DB.GetMixUnscoped(ctx, mixID)
	if err != nil {
		return 0, err
	}
	steps, _, err := h.mixSteps(ctx, *m, 20)
	if err != nil {
		return 0, err
	}
	if len(steps) == 0 {
		return 0, nil
	}
	ids := make([]string, 0, len(steps))
	for _, s := range steps {
		ids = append(ids, s.Track.ID)
	}
	if _, err := h.DB.PublishMixPlaylist(ctx, m.ID, m.UserID, m.Name, "Soncore smart mix", ids); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// RefreshDueMixes regenerates every published mix whose refresh interval has
// elapsed. Exported for the background loop and for tests.
func (h *Handler) RefreshDueMixes(ctx context.Context) (int, error) {
	refs, err := h.DB.PublishedMixPlaylists(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	done := 0
	for _, ref := range refs {
		if ref.RefreshIntervalMins <= 0 {
			continue // manual only
		}
		if now < ref.UpdatedAt+int64(ref.RefreshIntervalMins)*60 {
			continue
		}
		n, err := h.refreshMix(ctx, ref.MixID)
		if err != nil {
			h.Log.Warn("refresh published mix", "mix", ref.MixID, "err", err)
			continue
		}
		h.Log.Info("refreshed published mix", "mix", ref.MixID, "tracks", n)
		done++
	}
	return done, nil
}

// StartMixRefresher runs RefreshDueMixes on a ticker until ctx is cancelled.
func (h *Handler) StartMixRefresher(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 10 * time.Minute
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := h.RefreshDueMixes(ctx); err != nil {
					h.Log.Warn("mix refresher", "err", err)
				}
			}
		}
	}()
}
