package opensubsonic

import (
	"context"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"soncore/internal/auth"
	"soncore/internal/db"
	"soncore/internal/recommend"
	"soncore/internal/similar"
)

// apiTrack is a track plus the acoustic telemetry the UI renders as badges.
type apiTrack struct {
	db.Track
	BPM           *float64 `json:"bpm,omitempty"`
	Key           string   `json:"key,omitempty"` // Camelot, e.g. "8A"
	LUFS          *float64 `json:"lufs,omitempty"`
	Energy        *float64 `json:"energy,omitempty"`
	Brightness    *float64 `json:"brightness,omitempty"`
	Acousticness  *float64 `json:"acousticness,omitempty"`
	VocalPresence *float64 `json:"vocalPresence,omitempty"`
	Analysed      bool     `json:"analysed"`
}

func telemetryTrack(t db.Track, f *db.AudioFeatures) apiTrack {
	out := apiTrack{Track: t}
	if f == nil {
		return out
	}
	out.Analysed = true
	// Round for display: raw analysis floats (82.7503890991211 BPM) are noise
	// in a JSON payload that the UI renders as badges.
	out.BPM = roundPtr(f.BPM, 1)
	out.Key = f.MusicalKey
	out.LUFS = roundPtr(f.LUFSIntegrated, 1)
	out.Energy = roundPtr(f.Energy, 3)
	out.Brightness = roundPtr(f.Brightness, 3)
	out.Acousticness = roundPtr(f.Acousticness, 3)
	out.VocalPresence = roundPtr(f.VocalPresence, 3)
	return out
}

func roundPtr(v *float64, places int) *float64 {
	if v == nil {
		return nil
	}
	scale := math.Pow(10, float64(places))
	r := math.Round(*v*scale) / scale
	return &r
}

func userID(ctx context.Context) string {
	if c, ok := auth.ClaimsFrom(ctx); ok {
		return c.Sub
	}
	return ""
}

// clampCount keeps a client-supplied LIMIT inside a server budget. Explicit
// zero is preserved (it means "none of this kind"); negatives become zero.
func clampLimit(n, max int) int {
	if n < 0 {
		return 0
	}
	if n > max {
		return max
	}
	return n
}

// maxListIDs bounds repeated id parameters (star/scrobble/queue). A single
// request must not hold the write lock for thousands of individual inserts.
const maxListIDs = 500

func queryInt(r *http.Request, key string, def, max int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return def
	}
	if max > 0 && n > max {
		return max
	}
	return n
}

// apiLibraryTracks lists tracks with telemetry, newest first.
func (h *Handler) apiLibraryTracks(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 100, 500)
	offset := queryInt(r, "offset", 0, 0)
	q := r.URL.Query()

	ctx := r.Context()
	tracks, total, err := h.DB.BrowseTracks(ctx, db.TrackBrowse{
		Query:    q.Get("q"),
		Genre:    q.Get("genre"),
		ArtistID: q.Get("artistId"),
		AlbumID:  q.Get("albumId"),
		Starred:  q.Get("starred") == "true",
		UserID:   userID(ctx),
		Sort:     q.Get("sort"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.annotateTracks(ctx, userID(ctx), tracks)
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	features, err := h.DB.FeaturesByTrackIDs(ctx, ids)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	out := make([]apiTrack, 0, len(tracks))
	for _, t := range tracks {
		var f *db.AudioFeatures
		if v, ok := features[t.ID]; ok {
			f = &v
		}
		out = append(out, telemetryTrack(t, f))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"tracks": out,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// apiScan reports scan progress and, on POST, asks the scanner to start now.
func (h *Handler) apiScan(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && h.Trigger != nil {
		h.Trigger()
	}
	status, err := h.DB.ScanStatus(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	folders, ferr := h.DB.ListMusicFolders(r.Context())
	folderCount := len(folders)
	if ferr != nil || folderCount == 0 {
		folderCount = 1
	}
	analysed, err := h.DB.CountAudioFeatures(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	embedded, err := h.DB.CountTrackEmbeddings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scanning":    status.Scanning,
		"count":       status.Count,
		"current":     status.Current,
		"error":       status.Error,
		"lastScan":    status.LastScan,
		"startedAt":   status.StartedAt,
		"folderCount": folderCount,
		"analysed":    analysed,
		"embedded":    embedded,
	})
}

// apiTrack returns one track with telemetry.
func (h *Handler) apiTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	t, err := h.DB.GetTrack(ctx, id)
	if err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "track not found"})
		return
	}
	f, err := h.DB.GetAudioFeatures(ctx, id)
	if err != nil {
		f = nil
	}
	tracks := []db.Track{*t}
	h.annotateTracks(ctx, userID(ctx), tracks)
	writeJSON(w, http.StatusOK, map[string]any{"track": telemetryTrack(tracks[0], f)})
}

// apiLibraryAlbums lists albums with paging.
func (h *Handler) apiLibraryAlbums(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 100, 500)
	offset := queryInt(r, "offset", 0, 0)

	albums, err := h.DB.ListAlbums(r.Context(), db.AlbumAlphabeticalByName, limit, offset, 0, 0, "", userID(r.Context()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.annotateAlbums(r.Context(), userID(r.Context()), albums)
	for i := range albums {
		if albums[i].CoverArt == "" {
			albums[i].CoverArt = albums[i].ID
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": albums})
}

// apiLibraryArtists lists artists.
func (h *Handler) apiLibraryArtists(w http.ResponseWriter, r *http.Request) {
	artists, err := h.DB.ListArtists(r.Context(), false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.annotateArtists(r.Context(), userID(r.Context()), artists)
	// getCoverArt resolves an artist id to its first album's art; publish the
	// id so a client has something to request.
	for i := range artists {
		if artists[i].CoverArt == "" {
			artists[i].CoverArt = artists[i].ID
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"artists": artists})
}

// apiStats returns library, analysis and listening telemetry.
func (h *Handler) apiStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	lib, err := h.DB.Stats(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	playback, err := h.DB.PlaybackStats(ctx, userID(r.Context()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	top, err := h.DB.TopCompleted(ctx, userID(r.Context()), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"library":   lib,
		"playback":  playback,
		"topTracks": top,
	})
}

// analysisFeatures is the raw, unrounded feature set, for inspection.
type analysisFeatures struct {
	BPM              *float64  `json:"bpm,omitempty"`
	BPMConfidence    *float64  `json:"bpmConfidence,omitempty"`
	Key              string    `json:"key,omitempty"`
	KeyIndex         *int      `json:"keyIndex,omitempty"`
	KeyIsMinor       *bool     `json:"keyIsMinor,omitempty"`
	KeyConfidence    *float64  `json:"keyConfidence,omitempty"`
	LUFS             *float64  `json:"lufs,omitempty"`
	DynamicRange     *float64  `json:"dynamicRange,omitempty"`
	Energy           *float64  `json:"energy,omitempty"`
	Brightness       *float64  `json:"brightness,omitempty"`
	Acousticness     *float64  `json:"acousticness,omitempty"`
	VocalPresence    *float64  `json:"vocalPresence,omitempty"`
	SpectralCentroid *float64  `json:"spectralCentroid,omitempty"`
	SpectralRolloff  *float64  `json:"spectralRolloff,omitempty"`
	ZCR              *float64  `json:"zcr,omitempty"`
	Peak             *float64  `json:"peak,omitempty"`
	BandShares       []float64 `json:"bandShares,omitempty"`
	Analyzer         string    `json:"analyzer,omitempty"`
	AnalyzedAt       int64     `json:"analyzedAt,omitempty"`
}

func toAnalysisFeatures(f *db.AudioFeatures) analysisFeatures {
	return analysisFeatures{
		BPM: f.BPM, BPMConfidence: f.BPMConfidence,
		Key: f.MusicalKey, KeyIndex: f.KeyIndex, KeyIsMinor: f.KeyIsMinor,
		KeyConfidence: f.KeyConfidence, LUFS: f.LUFSIntegrated,
		DynamicRange: f.DynamicRange, Energy: f.Energy, Brightness: f.Brightness,
		Acousticness: f.Acousticness, VocalPresence: f.VocalPresence,
		SpectralCentroid: f.SpectralCentroid, SpectralRolloff: f.SpectralRolloff,
		ZCR: f.ZCR, Peak: f.Peak, BandShares: f.BandShares,
		Analyzer: f.Analyzer, AnalyzedAt: f.AnalyzedAt,
	}
}

type component struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type neighbour struct {
	Track      apiTrack `json:"track"`
	Similarity float64  `json:"similarity"`
}

// apiTrackAnalysis exposes everything the server believes about one track:
// the raw features, the named vector components, and its nearest neighbours in
// whichever space is active. This is the "inspect it manually" surface.
func (h *Handler) apiTrackAnalysis(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	track, err := h.DB.GetTrack(ctx, id)
	if err != nil {
		status := http.StatusInternalServerError
		if err == db.ErrNotFound {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "track not found"})
		return
	}

	out := map[string]any{"track": nil}
	var features *db.AudioFeatures
	if f, err := h.DB.GetAudioFeatures(ctx, id); err == nil {
		features = f
	}
	out["track"] = telemetryTrack(*track, features)

	if features != nil {
		out["features"] = toAnalysisFeatures(features)
		if raw, ok := similar.Components(features); ok {
			names := similar.Names()
			comps := make([]component, 0, len(raw))
			for i, v := range raw {
				comps = append(comps, component{Name: names[i], Value: round4(v)})
			}
			out["components"] = comps
		}
	}

	seed, space, err := h.spaceSeed(ctx, id)
	if err != nil {
		out["space"] = "none"
		writeJSON(w, http.StatusOK, out)
		return
	}
	out["space"] = space.String()

	hits, err := h.neighbours(ctx, seed, space, 11)
	if err != nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	list := make([]neighbour, 0, 10)
	seen := map[string]bool{neighbourKey(track.ArtistName, track.Title): true}
	for _, hit := range hits {
		if hit.TrackID == id {
			continue
		}
		t, err := h.DB.GetTrack(ctx, hit.TrackID)
		if err != nil {
			continue
		}
		// A single and the album cut often sit at distance ~0. Deduplicate
		// alternate editions by artist + normalised title, not just by id.
		key := neighbourKey(t.ArtistName, t.Title)
		if seen[key] {
			continue
		}
		seen[key] = true
		list = append(list, neighbour{
			Track:      telemetryTrack(*t, featuresOf(ctx, h, t.ID)),
			Similarity: round4(hit.Similarity),
		})
		if len(list) == 10 {
			break
		}
	}
	out["neighbours"] = list
	writeJSON(w, http.StatusOK, out)
}

// featuresOf is a small helper so neighbour rows also carry telemetry.
func featuresOf(ctx context.Context, h *Handler, trackID string) *db.AudioFeatures {
	f, err := h.DB.GetAudioFeatures(ctx, trackID)
	if err != nil {
		return nil
	}
	return f
}

// apiReanalyze queues one track for re-analysis (used while tuning the DSP).
func (h *Handler) apiReanalyze(w http.ResponseWriter, r *http.Request) {
	if h.Reanalyze == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "re-analysis is not available in this build",
		})
		return
	}
	id := chi.URLParam(r, "id")
	track, err := h.DB.GetTrack(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "track not found"})
		return
	}
	h.Reanalyze(track.ID, track.FilePath)
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": true, "trackId": track.ID})
}

// apiHistory returns the user's recent listening history. This is the raw
// material for habit analysis: every play with its completion ratio and
// whether it was skipped.
func (h *Handler) apiHistory(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 200)
	events, err := h.DB.RecentPlayback(r.Context(), userID(r.Context()), limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if events == nil {
		events = []db.PlaybackEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events, "limit": limit})
}

// apiListRecommendations returns the generated playlists with their tracks.
func (h *Handler) apiListRecommendations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recs, err := h.DB.ListRecommendations(ctx, userID(ctx))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	type recView struct {
		db.Recommendation
		Tracks     []apiTrack `json:"tracks"`
		DurationMS int64      `json:"durationMs"`
	}

	// `summary=1` is what the home page asks for: card metadata only, not three
	// hundred track objects with telemetry attached.
	summary := r.URL.Query().Get("summary") == "1"

	views := make([]recView, 0, len(recs))
	allIDs := make([]string, 0, len(recs)*30)
	tracksByRec := make(map[string][]db.Track, len(recs))
	coverByRec := make(map[string]string, len(recs))
	durationByRec := make(map[string]int64, len(recs))

	for _, rec := range recs {
		if rec.PlaylistID == "" {
			continue
		}
		if summary {
			// The card only needs the playlist totals; do not join tracks.
			pl, err := h.DB.GetPlaylistMeta(ctx, rec.PlaylistID)
			if err != nil {
				continue
			}
			coverByRec[rec.ID] = h.playlistCoverID(*pl)
			durationByRec[rec.ID] = pl.DurationMS
			rec.CoverArt = coverByRec[rec.ID]
			views = append(views, recView{Recommendation: rec, DurationMS: durationByRec[rec.ID]})
			continue
		}
		pl, tracks, err := h.DB.GetPlaylistFor(ctx, rec.PlaylistID, userID(ctx))
		if err != nil {
			continue
		}
		coverByRec[rec.ID] = h.playlistCoverID(*pl)
		durationByRec[rec.ID] = pl.DurationMS
		h.annotateTracks(ctx, userID(ctx), tracks)
		tracksByRec[rec.ID] = tracks
		for _, t := range tracks {
			allIDs = append(allIDs, t.ID)
		}
	}

	if !summary {
		features, err := h.DB.FeaturesByTrackIDs(ctx, allIDs)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		for _, rec := range recs {
			tracks, ok := tracksByRec[rec.ID]
			if !ok {
				continue
			}
			out := make([]apiTrack, 0, len(tracks))
			for _, t := range tracks {
				var f *db.AudioFeatures
				if v, ok := features[t.ID]; ok {
					f = &v
				}
				out = append(out, telemetryTrack(t, f))
			}
			rec.CoverArt = coverByRec[rec.ID]
			views = append(views, recView{
				Recommendation: rec,
				Tracks:         out,
				DurationMS:     durationByRec[rec.ID],
			})
		}
	}

	// Product order: what is most personal and time-sensitive first. The
	// cluster mixes are the generic fallback and belong last on the shelf.
	rank := map[string]int{
		"fresh": 0, "rediscover": 1, "repeat": 2, "genre": 3, "preset": 4, "cluster": 5,
	}
	sort.SliceStable(views, func(i, j int) bool {
		ri, rj := rank[views[i].Kind], rank[views[j].Kind]
		if ri != rj {
			return ri < rj
		}
		return views[i].Name < views[j].Name
	})

	writeJSON(w, http.StatusOK, map[string]any{"recommendations": views})
}

// apiRefreshRecommendations regenerates the user's generated playlists now.
func (h *Handler) apiRefreshRecommendations(w http.ResponseWriter, r *http.Request) {
	n, err := h.refreshUserRecommendations(r.Context(), userID(r.Context()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"generated": n})
}

// refreshUserRecommendations serialises generation for one user with the
// scheduler and the new-account bootstrap.
func (h *Handler) refreshUserRecommendations(ctx context.Context, uid string) (int, error) {
	h.recommendMu.Lock()
	defer h.recommendMu.Unlock()
	return recommend.Refresh(ctx, h.DB, recommend.Options{
		UserID:              uid,
		RefreshIntervalMins: recommendationIntervalMins,
	})
}

// recommendationIntervalMins is the default regeneration cadence (daily).
const recommendationIntervalMins = 1440

// New listening refreshes the playlists early: five distinct tracks or ten
// plays since the last generation is enough evidence to stop showing the
// library-shaped set produced before the account had a history.
const (
	refreshAfterNewTracks = 5
	refreshAfterNewPlays  = 10
)

// listeningSinceRefresh reports whether enough new listening has accumulated
// since the playlists were generated to justify an early refresh.
func (h *Handler) listeningSinceRefresh(ctx context.Context, uid string, recs []db.Recommendation) bool {
	latest := int64(0)
	for _, r := range recs {
		if r.GeneratedAt > latest {
			latest = r.GeneratedAt
		}
	}
	if latest == 0 {
		return false
	}
	plays, tracks, err := h.DB.ListeningSince(ctx, uid, latest)
	if err != nil {
		return false
	}
	return tracks >= refreshAfterNewTracks || plays >= refreshAfterNewPlays
}

// StartRecommendationRefresher generates playlists for every user at boot and
// regenerates them when their interval elapses.
func (h *Handler) StartRecommendationRefresher(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 30 * time.Minute
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		h.refreshRecommendations(ctx)
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.refreshRecommendations(ctx)
			}
		}
	}()
}

// legacyRecommendations reports rows produced before ADR-056/057: genre or
// preset shelves and numbered slot names. The next scheduler tick refreshes
// them so an upgraded install converges without waiting for the daily interval.
func legacyRecommendations(recs []db.Recommendation) bool {
	for _, r := range recs {
		if r.Kind == "genre" || r.Kind == "preset" {
			return true
		}
		if r.Name == "For You · Mix" || strings.HasPrefix(r.Name, "For You · Mix ") {
			return true
		}
		// Anchor-named rows generated before the reason stopped repeating the
		// title ("K-Pop. Built around …") need one rewrite too.
		anchor := strings.TrimPrefix(r.Name, "For You · ")
		if anchor != "" && strings.HasPrefix(r.Comment, anchor+". ") {
			return true
		}
	}
	return false
}

// generateRecommendations builds one user's playlists (used by the scheduler
// and by account creation).
func (h *Handler) generateRecommendations(ctx context.Context, uid string) error {
	n, err := h.refreshUserRecommendations(ctx, uid)
	if err != nil {
		return err
	}
	h.Log.Info("generated recommendation playlists", "user", uid, "count", n)
	return nil
}

func (h *Handler) refreshRecommendations(ctx context.Context) {
	users, err := h.DB.ListUserIDs(ctx)
	if err != nil {
		h.Log.Warn("recommendations: list users", "err", err)
		return
	}
	now := time.Now().Unix()
	for _, uid := range users {
		existing, err := h.DB.ListRecommendations(ctx, uid)
		if err != nil {
			h.Log.Warn("recommendations: list", "user", uid, "err", err)
			continue
		}
		// A user created after boot has no rows at all; bootstrap them on the
		// next tick too, otherwise a new account stays playlist-less until the
		// process restarts.
		due := len(existing) == 0
		if !due && legacyRecommendations(existing) {
			// Rows from the pre-ADR-056 generator (genre/preset shelves or
			// "For You · Mix N" names) are migrated on the next tick instead of
			// waiting up to a day for the interval.
			due = true
			h.Log.Info("recommendations: migrating legacy shelves and names", "user", uid)
		}
		if !due {
			pending, err := h.DB.DueRecommendations(ctx, uid, now)
			if err == nil && len(pending) > 0 {
				due = true
			}
		}
		if !due && h.listeningSinceRefresh(ctx, uid, existing) {
			due = true
			h.Log.Info("recommendations: new listening since generation", "user", uid)
		}
		if !due {
			continue
		}
		if err := h.generateRecommendations(ctx, uid); err != nil {
			h.Log.Warn("recommendations: refresh", "user", uid, "err", err)
		}
	}
}

// neighbourKey folds alternate editions together: "Usseewa (Single)" and
// "Usseewa" must not both appear in a track's own neighbour list.
func neighbourKey(artist, title string) string {
	clean := func(s string) string {
		s = strings.ToLower(s)
		if i := strings.IndexAny(s, "(["); i >= 0 {
			s = s[:i]
		}
		for _, word := range []string{
			"remaster", "remastered", "single", "album", "version",
			"deluxe", "edition", "explicit", "feat", "ft",
		} {
			s = strings.ReplaceAll(s, word, " ")
		}
		var b strings.Builder
		for _, r := range s {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		}
		return strings.Join(strings.Fields(b.String()), " ")
	}
	return clean(artist) + "|" + clean(title)
}
