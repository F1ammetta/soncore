// Package vibe turns a free-form prompt into a ranked, ordered set of tracks.
//
// It is a hybrid retriever. No single signal is trusted:
//
//	lexical   prompt words vs artist / album / genre / title (works with no model)
//	centroid  library clusters: "folk" -> the centre of your Folk tracks
//	semantic  CLAP text tower -> kNN against the audio embeddings
//
// Lists are fused with reciprocal rank fusion, so a signal that is merely
// plausible cannot dominate one that is exact. The mix engine then *orders*
// the result (harmonic/tempo transitions); numbers never decide what is
// included, which is why prompts no longer turn into hard BPM filters.
package vibe

import (
	"context"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"soncore/internal/db"
	"soncore/internal/mix"
)

// rrfK damps the contribution of low-ranked items in a ranked list.
const rrfK = 60.0

// ArtistRef is an artist the prompt named explicitly.
type ArtistRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Result is one resolved prompt.
type Result struct {
	Steps     []mix.Step
	Space     string
	Applied   []string
	Artists   []ArtistRef
	Matched   bool
	Diversity float64
}

// Searcher needs a database and, optionally, a prompt embedder. EmbedText may
// be nil: metadata and cluster retrieval still work.
type Searcher struct {
	DB        *db.DB
	EmbedText func(ctx context.Context, prompt string) ([]float32, error)
}

type scorer struct {
	scores  map[string]float64
	applied []string
	artists []ArtistRef
}

// flat adds a constant contribution to every track in a list. It uses the same
// 1/(k+1) scale as a top-ranked RRF hit, so flat and ranked signals are
// comparable instead of one drowning the other.
func (s *scorer) flat(ids []string, weight float64) {
	if len(ids) == 0 {
		return
	}
	contrib := weight / (rrfK + 1)
	for _, id := range ids {
		s.scores[id] += contrib
	}
}

func (s *scorer) ranked(hits []db.VectorHit, weight float64) {
	for i, hit := range hits {
		s.scores[hit.TrackID] += weight / (rrfK + float64(i+1))
	}
}

func (s *scorer) note(label string) {
	for _, existing := range s.applied {
		if existing == label {
			return
		}
	}
	s.applied = append(s.applied, label)
}

// Options controls a search.
//
// Diversity is nil for a preview (default 0.35). Saved mixes pass their own
// value. The BPM/energy ranges are only ever set by a *saved* mix, where the
// user configured them explicitly — a prompt can never produce one.
type Options struct {
	Count     int
	Diversity *float64
	MinBPM    *float64
	MaxBPM    *float64
	MinEnergy *float64
	MaxEnergy *float64
}

func (o Options) count() int {
	switch {
	case o.Count <= 0:
		return 20
	case o.Count > 100:
		return 100
	default:
		return o.Count
	}
}

func (o Options) diversity() float64 {
	if o.Diversity == nil {
		return 0.35
	}
	return *o.Diversity
}

// Search resolves a prompt into an ordered mix of at most opt.Count tracks.
func (s *Searcher) Search(ctx context.Context, prompt string, opt Options) (*Result, error) {
	count := opt.count()

	tracks, features, err := s.DB.TracksWithFeatures(ctx)
	if err != nil {
		return nil, err
	}
	embeddings, err := s.DB.AllTrackEmbeddings(ctx)
	if err != nil {
		return nil, err
	}
	acoustic, err := s.DB.AllTrackVectors(ctx)
	if err != nil {
		return nil, err
	}

	useEmbeddings := len(embeddings) > 0
	space := "acoustic+metadata"
	if useEmbeddings {
		space = "embedding+metadata"
	}

	byID := make(map[string]db.Track, len(tracks))
	artistTracks := map[string][]string{}
	artistIDs := map[string]string{}
	artistDisplay := map[string]string{}
	albumTracks := map[string][]string{}
	genreTracks := map[string][]string{}

	for i, t := range tracks {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		byID[t.ID] = t
		if t.ArtistName != "" {
			key := strings.ToLower(t.ArtistName)
			artistTracks[key] = append(artistTracks[key], t.ID)
			artistIDs[key] = t.ArtistID
			artistDisplay[key] = t.ArtistName
		}
		if t.AlbumName != "" {
			albumTracks[strings.ToLower(t.AlbumName)] = append(albumTracks[strings.ToLower(t.AlbumName)], t.ID)
		}
		if t.Genre != "" {
			for _, g := range splitGenres(t.Genre) {
				genreTracks[g] = append(genreTracks[g], t.ID)
			}
		}
	}

	sc := &scorer{scores: map[string]float64{}}
	tokens := tokenize(prompt)

	// ---------------------------------------------------------------- lexical
	// Tracks matched by any lexical signal become an acoustic anchor for the
	// semantic query (see the blend below).
	var anchorIDs []string
	anchorSeen := map[string]bool{}
	anchor := func(ids []string) {
		for _, id := range ids {
			if !anchorSeen[id] {
				anchorSeen[id] = true
				anchorIDs = append(anchorIDs, id)
			}
		}
	}

	matchedGenres := pickMatchesWith(tokens, genreTracks, 3, nameMatches)
	for _, g := range matchedGenres {
		sc.flat(genreTracks[g], 2.0)
		sc.note("genre: " + g)
		anchor(genreTracks[g])
	}
	matchedArtists := pickMatches(tokens, artistTracks, 3)
	for _, a := range matchedArtists {
		sc.flat(artistTracks[a], 3.0)
		sc.note("artist: " + artistDisplay[a])
		sc.artists = append(sc.artists, ArtistRef{ID: artistIDs[a], Name: artistDisplay[a]})
		anchor(artistTracks[a])
	}
	matchedAlbums := pickMatches(tokens, albumTracks, 2)
	for _, al := range matchedAlbums {
		sc.flat(albumTracks[al], 0.7)
		sc.note("album: " + al)
		anchor(albumTracks[al])
	}
	if hits := s.titleMatches(tracks, tokens); len(hits) > 0 {
		sc.flat(hits, 0.5)
		sc.note("title match")
		anchor(hits)
	}

	// ------------------------------------------------------- cluster grounding
	// A matched genre or artist becomes a *centre* in embedding space, so the
	// result includes tracks that sound like the cluster without sharing the
	// tag. This is what makes library-specific words work.
	if useEmbeddings {
		for _, g := range matchedGenres {
			if vec, ok := centroid(genreTracks[g], embeddings); ok {
				if hits, err := s.knn(ctx, vec, 200); err == nil {
					sc.ranked(hits, 1.2)
					sc.note("sounds like genre: " + g)
				}
			}
		}
		for _, a := range matchedArtists {
			if vec, ok := centroid(artistTracks[a], embeddings); ok {
				if hits, err := s.knn(ctx, vec, 200); err == nil {
					sc.ranked(hits, 1.5)
					sc.note("sounds like artist: " + a)
				}
			}
		}
	}

	// --------------------------------------------------------------- semantic
	if s.EmbedText != nil && useEmbeddings {
		if vec, err := s.EmbedText(ctx, prompt); err == nil {
			// Blend the text query with the acoustic centre of the tracks the
			// lexical layer already matched (0.6 audio / 0.4 text). This anchors
			// non-English prompts in real acoustic space, where the English-biased
			// text encoder is weak.
			query := vec
			if a, ok := centroid(anchorIDs, embeddings); ok {
				query = blend(vec, a, 0.4)
				sc.note("anchored semantic prompt")
			}
			if hits, err := s.knn(ctx, query, 200); err == nil && len(hits) > 0 {
				sc.ranked(hits, 2.0)
				sc.note("semantic prompt")
			}
		}
	}

	// --------------------------------------------------------------- assembly
	matched := len(sc.scores) > 0

	// Candidates: best fused tracks, plus everything when nothing matched.
	ids := make([]string, 0, len(sc.scores))
	if matched {
		for id := range sc.scores {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			if sc.scores[ids[i]] != sc.scores[ids[j]] {
				return sc.scores[ids[i]] > sc.scores[ids[j]]
			}
			return ids[i] < ids[j]
		})
		limit := count * 4
		if limit < 120 {
			limit = 120
		}
		if len(ids) > limit {
			ids = ids[:limit]
		}
	} else {
		// No signal: a generic but deterministic sample, ordered afterwards.
		for _, t := range tracks {
			ids = append(ids, t.ID)
		}
		sort.Strings(ids)
		if len(ids) > 200 {
			ids = ids[:200]
		}
	}

	var maxScore float64
	for _, id := range ids {
		if sc.scores[id] > maxScore {
			maxScore = sc.scores[id]
		}
	}

	pool := make([]mix.Candidate, 0, len(ids))
	for _, id := range ids {
		t, ok := byID[id]
		if !ok {
			continue
		}
		var vector []float32
		if useEmbeddings {
			vector = embeddings[id]
		} else {
			vector = acoustic[id]
		}
		if len(vector) == 0 {
			continue
		}
		f := features[id]
		c := mix.Candidate{
			TrackID:  t.ID,
			AlbumID:  t.AlbumID,
			ArtistID: t.ArtistID,
			Vector:   vector,
			Prior:    0.5,
		}
		if matched && maxScore > 0 {
			c.Prior = sc.scores[id] / maxScore
		}
		if f.BPM != nil {
			c.BPM, c.HasBPM = *f.BPM, true
		}
		if f.Energy != nil {
			c.Energy, c.HasEnergy = *f.Energy, true
		}
		c.Camelot = f.MusicalKey
		pool = append(pool, c)
	}

	steps := mix.Build(pool, mix.Params{
		Count:         count,
		Diversity:     opt.diversity(),
		MaxCandidates: 400,
		MinBPM:        opt.MinBPM,
		MaxBPM:        opt.MaxBPM,
		MinEnergy:     opt.MinEnergy,
		MaxEnergy:     opt.MaxEnergy,
	})

	return &Result{
		Steps:     steps,
		Space:     space,
		Applied:   sc.applied,
		Artists:   sc.artists,
		Matched:   matched,
		Diversity: opt.diversity(),
	}, nil
}

func (s *Searcher) knn(ctx context.Context, vec []float32, k int) ([]db.VectorHit, error) {
	blob, err := db.SerializeVector(vec)
	if err != nil {
		return nil, err
	}
	return s.DB.SimilarTracksByEmbedding(ctx, blob, k)
}

// titleMatches returns tracks whose title contains a prompt token.
func (s *Searcher) titleMatches(tracks []db.Track, tokens []string) []string {
	if len(tokens) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range tracks {
		title := strings.ToLower(t.Title)
		for _, tok := range tokens {
			if metadataMatch(title, tok) {
				if !seen[t.ID] {
					seen[t.ID] = true
					out = append(out, t.ID)
				}
				break
			}
		}
	}
	return out
}

// pickMatches returns up to limit index keys that a prompt token matches,
// longest key first so "arctic monkeys" wins over a token "arctic".
func pickMatches(tokens []string, index map[string][]string, limit int) []string {
	return pickMatchesWith(tokens, index, limit, metadataMatch)
}

func pickMatchesWith(tokens []string, index map[string][]string, limit int, match func(string, string) bool) []string {
	if len(tokens) == 0 || len(index) == 0 {
		return nil
	}
	keys := make([]string, 0, len(index))
	for key := range index {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})

	var out []string
	for _, key := range keys {
		for _, tok := range tokens {
			if match(key, tok) {
				out = append(out, key)
				break
			}
		}
		if len(out) == limit {
			break
		}
	}
	return out
}

// nameMatches is deliberately conservative.
//
//   - ASCII tokens must match on word boundaries, so "night" does not match
//     "Nightcore" (that bug sent a chill prompt to a nightcore artist).
//   - CJK tokens match as substrings, because those scripts have no spaces.
//   - Two-letter tokens only match exactly, so "in" cannot select half the
//     library.
//   - Metadata noise ("live", "remaster", "disc") never seeds a lexical match;
//     the semantic layer still sees the full prompt.
func nameMatches(name, token string) bool {
	if name == "" || token == "" {
		return false
	}
	if name == token {
		return true
	}
	if stopword(token) {
		return false
	}
	// CJK has no word boundaries and two-character words are meaningful, so
	// substring matching is correct there. Tokenisation already dropped
	// single-rune tokens.
	if nonASCII(token) {
		return strings.Contains(name, token)
	}
	if utf8.RuneCountInString(token) < 3 {
		return false
	}
	return containsWord(name, token)
}

var stopwords = map[string]bool{
	"the": true, "and": true, "with": true, "from": true, "into": true,
	"your": true, "you": true, "for": true, "live": true, "vol": true,
	"disc": true, "remaster": true, "remastered": true, "version": true,
	"edition": true, "deluxe": true, "soundtrack": true, "original": true,
	"complete": true, "best": true, "greatest": true, "collection": true,
	"anthology": true, "feat": true, "featuring": true,
}

func stopword(token string) bool { return stopwords[token] }

// moodWords are meaningful as *intent* but useless as metadata identifiers:
// "night" in "Black Night" says nothing about the track. They are blocked from
// artist/album/title matching, and still reach the semantic layer (and genre
// matching, where "dark" or "dream" can be a real tag).
var moodWords = map[string]bool{
	"night": true, "nights": true, "day": true, "days": true, "love": true,
	"life": true, "world": true, "time": true, "dream": true, "dreams": true,
	"rain": true, "fire": true, "light": true, "dark": true, "blue": true,
	"black": true, "white": true, "red": true, "gold": true, "heart": true,
	"summer": true, "winter": true, "spring": true, "autumn": true,
}

// metadataMatch applies the mood-word filter on top of nameMatches.
func metadataMatch(name, token string) bool {
	if moodWords[token] {
		return false
	}
	return nameMatches(name, token)
}

func nonASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// containsWord reports whether token appears in name delimited by non-word
// bytes. name is already lowercased.
func containsWord(name, token string) bool {
	for from := 0; from <= len(name)-len(token); {
		i := strings.Index(name[from:], token)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(token)
		leftOK := start == 0 || !isWordByte(name[start-1])
		rightOK := end == len(name) || !isWordByte(name[end])
		if leftOK && rightOK {
			return true
		}
		from = start + 1
	}
	return false
}

func isWordByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// splitGenres handles multi-valued genre tags ("Rock; Pop", "Jazz/Fusion").
func splitGenres(raw string) []string {
	fields := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return r == ';' || r == '/' || r == ','
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// tokenize lowercases and splits on anything that is not a letter or digit.
func tokenize(prompt string) []string {
	fields := strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		if utf8.RuneCountInString(f) < 2 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// blend mixes two vectors: textWeight of `text`, the rest of `audio`, then
// normalises.
func blend(text, audio []float32, textWeight float64) []float32 {
	if len(text) != len(audio) {
		return text
	}
	out := make([]float32, len(text))
	var norm float64
	for i := range text {
		v := textWeight*float64(text[i]) + (1-textWeight)*float64(audio[i])
		out[i] = float32(v)
		norm += v * v
	}
	if norm <= 1e-12 {
		return text
	}
	norm = math.Sqrt(norm)
	for i := range out {
		out[i] = float32(float64(out[i]) / norm)
	}
	return out
}

// centroid averages the embeddings of a set of tracks and normalises the
// result. Tracks without an embedding are ignored.
func centroid(ids []string, vectors map[string][]float32) ([]float32, bool) {
	dim := 0
	for _, id := range ids {
		if v := vectors[id]; len(v) > 0 {
			dim = len(v)
			break
		}
	}
	if dim == 0 {
		return nil, false
	}

	sum := make([]float64, dim)
	n := 0
	for _, id := range ids {
		v := vectors[id]
		if len(v) != dim {
			continue
		}
		for i, x := range v {
			sum[i] += float64(x)
		}
		n++
	}
	if n == 0 {
		return nil, false
	}

	out := make([]float32, dim)
	var norm float64
	for i := range sum {
		sum[i] /= float64(n)
		norm += sum[i] * sum[i]
	}
	if norm <= 1e-12 {
		return nil, false
	}
	norm = math.Sqrt(norm)
	for i := range sum {
		out[i] = float32(sum[i] / norm)
	}
	return out, true
}
