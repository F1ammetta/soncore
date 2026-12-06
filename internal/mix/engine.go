package mix

import (
	"math"
	"sort"
)

// Candidate is one selectable track with the signals the engine needs.
type Candidate struct {
	TrackID  string
	AlbumID  string
	ArtistID string

	// Vector is the search-space representation (CLAP embedding or acoustic
	// descriptor). All candidates in one Build call must share a space.
	Vector []float32

	BPM       float64
	HasBPM    bool
	Energy    float64
	HasEnergy bool
	// Camelot is the wheel code, e.g. "8A".
	Camelot string

	// Prior is the relevance used when a mix has no seeds (e.g. play count).
	Prior float64
}

// Params controls selection and ordering.
type Params struct {
	// Count is the number of tracks to select.
	Count int
	// Diversity is 0 (pure similarity) .. 1 (max novelty).
	Diversity float64
	// SeedTracks are track IDs used as the sonic centroid.
	SeedTracks []string
	// MinBPM/MaxBPM are inclusive bounds; nil means unset.
	MinBPM, MaxBPM *float64
	// MinEnergy/MaxEnergy are 0..1 bounds; nil means unset.
	MinEnergy, MaxEnergy *float64
	// MaxCandidates caps the pool *after* relevance is computed, keeping the
	// best ones. 0 means no cap. Interactive callers set this so MMR stays
	// linear as the library grows.
	MaxCandidates int
}

// Step is one selected track plus how it relates to the previous one.
type Step struct {
	Candidate
	// Relevance is the similarity to the seed centroid, 0..1.
	Relevance float64
	// Transition is the quality of the move from the previous track, 0..1
	// (1 for the first track).
	Transition float64
	// KeyRelation is one of: same key, relative, adjacent, wheel, modulation,
	// unknown.
	KeyRelation string
	// BPMDelta is the tempo change from the previous track (0 for the first).
	BPMDelta float64
}

// Build selects and orders tracks for a mix.
//
// Selection is maximal marginal relevance (MMR): each pick maximises
// `lambda*relevance - (1-lambda)*maxSimilarityToAlreadyPicked`. Ordering is a
// greedy nearest-neighbour walk that minimises harmonic and tempo disruption,
// starting from the most relevant track.
//
// Deterministic: ties break on TrackID, so the same input yields the same mix.
func Build(pool []Candidate, p Params) []Step {
	count := p.Count
	if count <= 0 {
		return nil
	}
	diversity := clamp(p.Diversity, 0, 1)
	lambda := 1 - diversity

	candidates := filter(pool, p)
	if len(candidates) == 0 {
		return nil
	}

	relevance := make([]float64, len(candidates))
	if centroid, ok := seedCentroid(candidates, p.SeedTracks); ok {
		for i, c := range candidates {
			relevance[i] = similarity(c.Vector, centroid)
		}
	} else {
		for i, c := range candidates {
			relevance[i] = clamp(c.Prior, 0, 1)
		}
	}

	if p.MaxCandidates > 0 && len(candidates) > p.MaxCandidates {
		order := make([]int, len(candidates))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return relevance[order[a]] > relevance[order[b]] })
		keep := order[:p.MaxCandidates]
		sort.Ints(keep)

		capped := make([]Candidate, 0, len(keep))
		cappedRel := make([]float64, 0, len(keep))
		for _, idx := range keep {
			capped = append(capped, candidates[idx])
			cappedRel = append(cappedRel, relevance[idx])
		}
		candidates, relevance = capped, cappedRel
	}

	selected := make([]int, 0, count)
	used := make([]bool, len(candidates))
	// penalty[i] is the maximum similarity to anything already picked. Update
	// it once per pick instead of recomputing every pair in the inner loop;
	// with 512-d vectors the old shape was O(count²·N·dim).
	penalty := make([]float64, len(candidates))
	for len(selected) < count && len(selected) < len(candidates) {
		best := -1
		bestScore := math.Inf(-1)
		for i := range candidates {
			if used[i] {
				continue
			}
			score := lambda*relevance[i] - (1-lambda)*penalty[i]
			if score > bestScore || (score == bestScore && best >= 0 && candidates[i].TrackID < candidates[best].TrackID) {
				best, bestScore = i, score
			}
		}
		if best < 0 {
			break
		}
		used[best] = true
		selected = append(selected, best)
		for i := range candidates {
			if used[i] {
				continue
			}
			if s := similarity(candidates[i].Vector, candidates[best].Vector); s > penalty[i] {
				penalty[i] = s
			}
		}
	}

	return order(candidates, selected, relevance)
}

func filter(pool []Candidate, p Params) []Candidate {
	out := make([]Candidate, 0, len(pool))
	for _, c := range pool {
		if p.MinBPM != nil && (!c.HasBPM || c.BPM < *p.MinBPM) {
			continue
		}
		if p.MaxBPM != nil && (!c.HasBPM || c.BPM > *p.MaxBPM) {
			continue
		}
		if p.MinEnergy != nil && (!c.HasEnergy || c.Energy < *p.MinEnergy) {
			continue
		}
		if p.MaxEnergy != nil && (!c.HasEnergy || c.Energy > *p.MaxEnergy) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func seedCentroid(candidates []Candidate, seeds []string) ([]float32, bool) {
	want := make(map[string]bool, len(seeds))
	for _, id := range seeds {
		want[id] = true
	}
	dim := 0
	for _, c := range candidates {
		if want[c.TrackID] && len(c.Vector) > 0 {
			dim = len(c.Vector)
			break
		}
	}
	if dim == 0 {
		return nil, false
	}

	sum := make([]float64, dim)
	n := 0
	for _, c := range candidates {
		if !want[c.TrackID] || len(c.Vector) != dim {
			continue
		}
		for i, v := range c.Vector {
			sum[i] += float64(v)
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

// similarity maps cosine to 0..1.
func similarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	return clamp((dot+1)/2, 0, 1)
}

// order sorts the selection into a listenable sequence.
//
// Greedy nearest-neighbour first (fast, good start), then 2-opt: reversing a
// segment is cheap and removes the "transition cliff" greedy leaves at the end
// of a playlist when the only remaining tracks clash harmonically.
func order(candidates []Candidate, selected []int, relevance []float64) []Step {
	seq := greedyOrder(candidates, selected, relevance)
	seq = twoOpt(candidates, seq)
	return buildSteps(candidates, seq, relevance)
}

func greedyOrder(candidates []Candidate, selected []int, relevance []float64) []int {
	remaining := append([]int(nil), selected...)
	sort.SliceStable(remaining, func(a, b int) bool {
		return relevance[remaining[a]] > relevance[remaining[b]]
	})

	seq := make([]int, 0, len(remaining))
	seq = append(seq, remaining[0])
	remaining = remaining[1:]

	for len(remaining) > 0 {
		prev := candidates[seq[len(seq)-1]]
		bestIdx := 0
		bestCost := math.Inf(1)
		for i, idx := range remaining {
			cost, _ := transitionCost(prev, candidates[idx])
			tie := cost == bestCost && candidates[idx].TrackID < candidates[remaining[bestIdx]].TrackID
			if cost < bestCost || tie {
				bestIdx, bestCost = i, cost
			}
		}
		seq = append(seq, remaining[bestIdx])
		remaining = append(remaining[:bestIdx], remaining[bestIdx+1:]...)
	}
	return seq
}

// twoOpt reverses segments while it lowers the total transition cost. The first
// track stays fixed (it is the most relevant); N=20 means this is microseconds.
func twoOpt(candidates []Candidate, seq []int) []int {
	n := len(seq)
	if n < 4 {
		return seq
	}

	cost := func(a, b int) float64 {
		c, _ := transitionCost(candidates[a], candidates[b])
		return c
	}

	const maxPasses = 8
	for pass := 0; pass < maxPasses; pass++ {
		improved := false
		for i := 1; i < n-1; i++ {
			for j := i + 1; j < n; j++ {
				before := cost(seq[i-1], seq[i])
				if j+1 < n {
					before += cost(seq[j], seq[j+1])
				}
				after := cost(seq[i-1], seq[j])
				if j+1 < n {
					after += cost(seq[i], seq[j+1])
				}
				if after < before-1e-9 {
					for a, b := i, j; a < b; a, b = a+1, b-1 {
						seq[a], seq[b] = seq[b], seq[a]
					}
					improved = true
				}
			}
		}
		if !improved {
			break
		}
	}
	return seq
}

func buildSteps(candidates []Candidate, seq []int, relevance []float64) []Step {
	steps := make([]Step, 0, len(seq))
	for pos, idx := range seq {
		c := candidates[idx]
		step := Step{
			Candidate: c,
			Relevance: round4(relevance[idx]),
		}
		if pos == 0 {
			step.Transition = 1
		} else {
			cost, relation := transitionCost(candidates[seq[pos-1]], c)
			step.Transition = round4(1 - cost)
			step.KeyRelation = relation
			step.BPMDelta = round4(c.BPM - candidates[seq[pos-1]].BPM)
		}
		steps = append(steps, step)
	}
	return steps
}

// transitionCost combines harmonic and rhythmic distance into 0..1.
// TransitionCost exposes the transition model to callers that sequence tracks
// outside Build (the recommendation layer's energy arc).
func TransitionCost(a, b Candidate) (float64, string) { return transitionCost(a, b) }

func transitionCost(a, b Candidate) (float64, string) {
	keyCost, relation := CamelotCost(a.Camelot, b.Camelot)

	bpmCost := 0.3 // unknown tempo is mildly disruptive
	if a.HasBPM && b.HasBPM && a.BPM > 0 && b.BPM > 0 {
		bpmCost = clamp(math.Abs(math.Log2(b.BPM/a.BPM))/0.25, 0, 1)
	}
	energyCost := 0.3
	if a.HasEnergy && b.HasEnergy {
		energyCost = clamp(math.Abs(b.Energy-a.Energy), 0, 1)
	}

	return clamp(0.45*keyCost+0.35*bpmCost+0.20*energyCost, 0, 1), relation
}

// CamelotCost returns the harmonic distance between two wheel codes.
//
// 8A -> 9A is adjacent (one step), 8A -> 8B is the relative major/minor, and
// arbitrary pairs on the wheel are scaled by the circular distance.
func CamelotCost(a, b string) (float64, string) {
	na, ma, oka := parseCamelot(a)
	nb, mb, okb := parseCamelot(b)
	if !oka || !okb {
		return 0.5, "unknown"
	}
	if na == nb && ma == mb {
		return 0, "same key"
	}
	if na == nb {
		return 0.1, "relative"
	}

	diff := na - nb
	if diff < 0 {
		diff = -diff
	}
	if diff > 6 {
		diff = 12 - diff
	}
	d := float64(diff)
	if ma == mb {
		if d == 1 {
			return clamp(d/6, 0, 1), "adjacent"
		}
		return clamp(d/6, 0, 1), "wheel"
	}
	return clamp((d+1)/7, 0, 1), "modulation"
}

func parseCamelot(code string) (num int, minor bool, ok bool) {
	if len(code) < 2 || len(code) > 3 {
		return 0, false, false
	}
	letter := code[len(code)-1]
	switch letter {
	case 'A', 'a':
		minor = true
	case 'B', 'b':
		minor = false
	default:
		return 0, false, false
	}
	n := 0
	for _, c := range code[:len(code)-1] {
		if c < '0' || c > '9' {
			return 0, false, false
		}
		n = n*10 + int(c-'0')
	}
	if n < 1 || n > 12 {
		return 0, false, false
	}
	return n, minor, true
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
