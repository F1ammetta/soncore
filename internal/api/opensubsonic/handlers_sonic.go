package opensubsonic

import (
	"context"
	"errors"
	"math"
	"net/http"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// maxSonicCount bounds client-requested result sizes so a single call cannot
// scan an unbounded neighbourhood.
const maxSonicCount = 100

// vectorSpace identifies which similarity index a request is using. Embeddings
// are preferred when both endpoints have one; acoustic descriptors are the
// always-available fallback.
type vectorSpace int

const (
	spaceAcoustic vectorSpace = iota
	spaceEmbedding
)

func (s vectorSpace) String() string {
	if s == spaceEmbedding {
		return "embedding"
	}
	return "acoustic"
}

// spaceSeed returns a track's vector in the preferred available space.
func (h *Handler) spaceSeed(ctx context.Context, trackID string) (db.VectorBlob, vectorSpace, error) {
	if blob, err := h.DB.TrackEmbedding(ctx, trackID); err == nil {
		return blob, spaceEmbedding, nil
	} else if !errors.Is(err, db.ErrNotFound) {
		return nil, 0, err
	}
	blob, err := h.DB.TrackVector(ctx, trackID)
	if err != nil {
		return nil, 0, err
	}
	return blob, spaceAcoustic, nil
}

// neighbours queries `limit` rows from a space.
func (h *Handler) neighbours(ctx context.Context, seed db.VectorBlob, space vectorSpace, limit int) ([]db.VectorHit, error) {
	if space == spaceEmbedding {
		return h.DB.SimilarTracksByEmbedding(ctx, seed, limit)
	}
	return h.DB.SimilarTracks(ctx, seed, limit)
}

// getSonicSimilarTracks implements the OpenSubsonic `sonicSimilarity`
// extension: k-nearest tracks in the embedding space when available, acoustic
// descriptors otherwise.
//
// A track that exists but has not been analysed yields an empty `sonicMatch`
// rather than an error: the library may still be analysing, and clients handle
// an empty list gracefully.
func (h *Handler) getSonicSimilarTracks(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	count := clampCount(q.int("count", 10))

	ctx := r.Context()
	if _, err := h.DB.GetTrack(ctx, id); err != nil {
		h.fail(w, r, err)
		return
	}

	seed, space, err := h.spaceSeed(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		// Not analysed yet: valid, empty result.
		env := NewEnvelope()
		Write(w, r, env, h.Cfg.DefaultFormat)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}

	matches, err := h.sonicMatches(ctx, id, seed, space, count)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateChildren(ctx, p.User.ID, matches)

	env := NewEnvelope()
	env.SonicMatch = matches
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// findSonicPath implements the second half of the `sonicSimilarity` extension:
// a bounded greedy walk from startSongId towards endSongId through the kNN
// graph. The contract is that the first entry is the start and the last is the
// end, so a direct jump is used when the walk cannot improve.
func (h *Handler) findSonicPath(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	startID := q.str("startSongId", "")
	endID := q.str("endSongId", "")
	if startID == "" || endID == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: startSongId/endSongId", h.Cfg.DefaultFormat)
		return
	}
	maxLen := q.int("count", 25)
	if maxLen < 2 {
		maxLen = 2
	}
	if maxLen > maxSonicCount {
		maxLen = maxSonicCount
	}

	ctx := r.Context()
	if _, err := h.DB.GetTrack(ctx, startID); err != nil {
		h.fail(w, r, err)
		return
	}
	if _, err := h.DB.GetTrack(ctx, endID); err != nil {
		h.fail(w, r, err)
		return
	}

	path, err := h.buildSonicPath(ctx, startID, endID, maxLen)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateChildren(ctx, p.User.ID, path)

	env := NewEnvelope()
	env.SonicMatch = path
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getSimilarSongs is the legacy (pre-ID3) variant: same ranking, old envelope.
func (h *Handler) getSimilarSongs(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.similarSongs(w, r, p, q, false)
}

// getSimilarSongs2 is the ID3 variant.
func (h *Handler) getSimilarSongs2(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.similarSongs(w, r, p, q, true)
}

func (h *Handler) similarSongs(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params, modern bool) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	count := clampCount(q.int("count", 10))
	ctx := r.Context()

	track, err := h.DB.GetTrack(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	tracks, err := h.similarTracks(ctx, track, count, p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	h.annotateTracks(ctx, p.User.ID, tracks)
	out := &Songs{Songs: make([]Child, 0, len(tracks))}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	if modern {
		env.SimilarSongs2 = out
	} else {
		env.SimilarSongs = out
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// sonicMatches resolves the k nearest analysed tracks, excluding the seed.
func (h *Handler) sonicMatches(ctx context.Context, id string, seed db.VectorBlob, space vectorSpace, count int) ([]SonicMatch, error) {
	// Ask for one extra row: the seed is always its own nearest neighbour.
	hits, err := h.neighbours(ctx, seed, space, count+1)
	if err != nil {
		return nil, err
	}

	out := make([]SonicMatch, 0, count)
	for _, hit := range hits {
		if hit.TrackID == id {
			continue
		}
		t, err := h.DB.GetTrack(ctx, hit.TrackID)
		if err != nil {
			// A dangling vector can only appear if a trigger was dropped;
			// skip rather than fail the whole request.
			continue
		}
		out = append(out, SonicMatch{Entry: toChild(*t), Similarity: round4(hit.Similarity)})
		if len(out) == count {
			break
		}
	}
	return out, nil
}

// similarTracks returns full tracks for getSimilarSongs{,2}, falling back to
// album/artist neighbours when a track has no vector at all.
func (h *Handler) similarTracks(ctx context.Context, seed *db.Track, count int, uid string) ([]db.Track, error) {
	blob, space, err := h.spaceSeed(ctx, seed.ID)
	if err == nil {
		hits, err := h.neighbours(ctx, blob, space, count+1)
		if err != nil {
			return nil, err
		}
		out := make([]db.Track, 0, count)
		for _, hit := range hits {
			if hit.TrackID == seed.ID {
				continue
			}
			t, err := h.DB.GetTrack(ctx, hit.TrackID)
			if err != nil {
				continue
			}
			out = append(out, *t)
			if len(out) == count {
				return out, nil
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	} else if !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}

	// Not analysed yet: fall back to same album, then same artist.
	var out []db.Track
	seen := map[string]bool{seed.ID: true}
	if seed.AlbumID != "" {
		if albumTracks, err := h.DB.ListTracksByAlbum(ctx, seed.AlbumID); err == nil {
			for _, t := range albumTracks {
				if seen[t.ID] {
					continue
				}
				seen[t.ID] = true
				out = append(out, t)
				if len(out) == count {
					return out, nil
				}
			}
		}
	}
	if seed.ArtistName != "" {
		if artistTracks, err := h.DB.TopSongsByArtist(ctx, seed.ArtistName, count*2, uid); err == nil {
			for _, t := range artistTracks {
				if seen[t.ID] {
					continue
				}
				seen[t.ID] = true
				out = append(out, t)
				if len(out) == count {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

// buildSonicPath performs a bounded greedy walk towards the target.
//
// Heuristic, not A*: it looks up the target's neighbourhood once (up to 256
// vectors) to know which tracks are "closer to the end", then repeatedly steps
// to the neighbour of the current track with the best score. When the walk
// cannot improve it jumps directly to the end, which still satisfies the
// "starts with start and ends with end" contract.
//
// Both endpoints must live in the same space; when the start has no embedding
// the whole walk uses acoustic vectors, and vice versa.
func (h *Handler) buildSonicPath(ctx context.Context, startID, endID string, maxLen int) ([]SonicMatch, error) {
	if startID == endID {
		t, err := h.DB.GetTrack(ctx, startID)
		if err != nil {
			return nil, err
		}
		return []SonicMatch{{Entry: toChild(*t), Similarity: 1}}, nil
	}

	space := spaceAcoustic
	if _, err := h.DB.TrackEmbedding(ctx, startID); err == nil {
		if _, err := h.DB.TrackEmbedding(ctx, endID); err == nil {
			space = spaceEmbedding
		}
	}

	endVec, err := h.spaceVector(ctx, endID, space)
	if err != nil {
		return h.directPath(ctx, startID, endID)
	}

	endHits, err := h.neighbours(ctx, endVec, space, 256)
	if err != nil {
		return h.directPath(ctx, startID, endID)
	}
	scoreToEnd := make(map[string]float64, len(endHits)+1)
	scoreToEnd[endID] = 1
	for _, hit := range endHits {
		scoreToEnd[hit.TrackID] = hit.Similarity
	}

	type step struct {
		id         string
		transition float64
	}
	path := []step{{id: startID, transition: 1}}
	visited := map[string]bool{startID: true}
	current := startID

	for len(path) < maxLen {
		currentVec, err := h.spaceVector(ctx, current, space)
		if err != nil {
			break
		}
		neighbours, err := h.neighbours(ctx, currentVec, space, 32)
		if err != nil {
			break
		}

		bestID := ""
		bestScore := scoreToEnd[current]
		bestTransition := 0.0
		for _, nb := range neighbours {
			if visited[nb.TrackID] {
				continue
			}
			score, known := scoreToEnd[nb.TrackID]
			if !known {
				continue
			}
			if nb.TrackID == endID {
				score = 1
			}
			if score > bestScore {
				bestID, bestScore, bestTransition = nb.TrackID, score, nb.Similarity
			}
		}
		if bestID == "" {
			break
		}
		visited[bestID] = true
		path = append(path, step{id: bestID, transition: bestTransition})
		if bestID == endID {
			break
		}
		current = bestID
	}

	if path[len(path)-1].id != endID {
		// Direct jump: similarity of the end to the current tail.
		transition := 0.0
		if tailVec, err := h.spaceVector(ctx, path[len(path)-1].id, space); err == nil {
			if hits, err := h.neighbours(ctx, tailVec, space, 64); err == nil {
				for _, hit := range hits {
					if hit.TrackID == endID {
						transition = hit.Similarity
						break
					}
				}
			}
		}
		if len(path) >= maxLen {
			path = path[:maxLen-1]
		}
		path = append(path, step{id: endID, transition: transition})
	}

	out := make([]SonicMatch, 0, len(path))
	for _, s := range path {
		t, err := h.DB.GetTrack(ctx, s.id)
		if err != nil {
			continue
		}
		out = append(out, SonicMatch{Entry: toChild(*t), Similarity: round4(s.transition)})
	}
	return out, nil
}

// spaceVector fetches a track's vector from a specific space.
func (h *Handler) spaceVector(ctx context.Context, trackID string, space vectorSpace) (db.VectorBlob, error) {
	if space == spaceEmbedding {
		return h.DB.TrackEmbedding(ctx, trackID)
	}
	return h.DB.TrackVector(ctx, trackID)
}

// directPath returns [start, end] when no vector exists to navigate with.
func (h *Handler) directPath(ctx context.Context, startID, endID string) ([]SonicMatch, error) {
	out := make([]SonicMatch, 0, 2)
	for i, id := range []string{startID, endID} {
		t, err := h.DB.GetTrack(ctx, id)
		if err != nil {
			return nil, err
		}
		similarity := 0.0
		if i == 0 {
			similarity = 1
		}
		out = append(out, SonicMatch{Entry: toChild(*t), Similarity: similarity})
	}
	return out, nil
}

func clampCount(n int) int {
	if n < 1 {
		return 1
	}
	if n > maxSonicCount {
		return maxSonicCount
	}
	return n
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
