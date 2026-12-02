package mix

import (
	"math"
	"reflect"
	"testing"
)

// vec returns a unit vector centred on `primary`, offset by `tail` on the next
// axis, so two candidates with the same primary are close.
func vec(dim, primary int, tail float64) []float32 {
	v := make([]float32, dim)
	v[primary%dim] = 1
	if tail != 0 {
		v[(primary+1)%dim] = float32(tail)
	}
	var norm float64
	for _, x := range v {
		norm += float64(x * x)
	}
	norm = math.Sqrt(norm)
	for i := range v {
		v[i] = float32(float64(v[i]) / norm)
	}
	return v
}

func cand(id string, primary int, bpm, energy float64, key string) Candidate {
	return Candidate{
		TrackID: id, Vector: vec(16, primary, 0),
		BPM: bpm, HasBPM: bpm > 0,
		Energy: energy, HasEnergy: true,
		Camelot: key,
	}
}

func TestBuildEmptyPool(t *testing.T) {
	if got := Build(nil, Params{Count: 5}); got != nil {
		t.Fatalf("got %v", got)
	}
}

func TestFiltersRespectRanges(t *testing.T) {
	pool := []Candidate{
		cand("slow", 0, 70, 0.2, "8A"),
		cand("mid", 1, 120, 0.5, "9A"),
		cand("fast", 2, 170, 0.9, "10A"),
	}
	got := Build(pool, Params{Count: 10, MinBPM: f(100), MaxBPM: f(140), MinEnergy: f(0.3), MaxEnergy: f(0.7)})
	if len(got) != 1 || got[0].TrackID != "mid" {
		t.Fatalf("got %v", ids(got))
	}
}

func TestSeedSimilarityDominatesAtZeroDiversity(t *testing.T) {
	pool := []Candidate{}
	for i := 0; i < 5; i++ {
		pool = append(pool, cand("a"+string(rune('0'+i)), 0, 120, 0.5, "8A"))
	}
	for i := 0; i < 5; i++ {
		pool = append(pool, cand("b"+string(rune('0'+i)), 12, 120, 0.5, "3B"))
	}
	seed := []string{"a0"}

	got := Build(pool, Params{Count: 4, Diversity: 0, SeedTracks: seed})
	for _, s := range got {
		if s.TrackID[0] != 'a' {
			t.Fatalf("diversity 0 picked %s outside the seed cluster: %v", s.TrackID, ids(got))
		}
	}
}

func TestDiversityEscapesTheSeedCluster(t *testing.T) {
	pool := []Candidate{}
	for i := 0; i < 5; i++ {
		pool = append(pool, cand("a"+string(rune('0'+i)), 0, 120, 0.5, "8A"))
	}
	for i := 0; i < 5; i++ {
		pool = append(pool, cand("b"+string(rune('0'+i)), 12, 120, 0.5, "3B"))
	}
	seed := []string{"a0"}

	got := Build(pool, Params{Count: 4, Diversity: 0.9, SeedTracks: seed})
	hasB := false
	for _, s := range got {
		if s.TrackID[0] == 'b' {
			hasB = true
		}
	}
	if !hasB {
		t.Fatalf("diversity 0.9 never left the seed cluster: %v", ids(got))
	}
}

func TestOrderingSmoothsTempo(t *testing.T) {
	// All equally relevant (same vector), so ordering is decided by transitions.
	var pool []Candidate
	for _, bpm := range []float64{120, 175, 122, 121} {
		pool = append(pool, Candidate{
			TrackID: "t" + formatInt(int(bpm)), Vector: vec(8, 0, 0),
			BPM: bpm, HasBPM: true, Energy: 0.5, HasEnergy: true, Camelot: "8A",
		})
	}
	got := Build(pool, Params{Count: 4})
	// The walk must take the small steps first (120 -> 121 -> 122) and leave
	// the unavoidable 53 BPM jump to the end, rather than jumping immediately.
	for i := 1; i < len(got)-1; i++ {
		delta := math.Abs(got[i].BPM - got[i-1].BPM)
		if delta > 5 {
			t.Fatalf("early jump of %.0f BPM in %v", delta, ids(got))
		}
	}
	if last := math.Abs(got[len(got)-1].BPM - got[len(got)-2].BPM); last < 40 {
		t.Fatalf("expected the large jump last, got %.0f in %v", last, ids(got))
	}
}

func TestCamelotCost(t *testing.T) {
	cases := []struct {
		a, b     string
		wantCost float64
		wantRel  string
	}{
		{"8A", "8A", 0, "same key"},
		{"8A", "8B", 0.1, "relative"},
		{"8A", "9A", 1.0 / 6.0, "adjacent"},
		{"8A", "7A", 1.0 / 6.0, "adjacent"},
		{"8A", "2A", 1, "wheel"}, // 6 steps apart
		{"8A", "8C", 0.5, "unknown"},
		{"", "8A", 0.5, "unknown"},
	}
	for _, c := range cases {
		cost, rel := CamelotCost(c.a, c.b)
		if math.Abs(cost-c.wantCost) > 1e-6 || rel != c.wantRel {
			t.Errorf("CamelotCost(%q,%q) = %.3f %q, want %.3f %q", c.a, c.b, cost, rel, c.wantCost, c.wantRel)
		}
	}
}

func TestDeterministic(t *testing.T) {
	pool := []Candidate{
		cand("x", 0, 120, 0.5, "8A"),
		cand("y", 1, 121, 0.5, "9A"),
		cand("z", 9, 90, 0.2, "3B"),
		cand("w", 4, 150, 0.8, "11A"),
	}
	p := Params{Count: 4, Diversity: 0.4, SeedTracks: []string{"x"}}
	a := Build(pool, p)
	b := Build(pool, p)
	if !reflect.DeepEqual(ids(a), ids(b)) {
		t.Fatalf("non-deterministic: %v vs %v", ids(a), ids(b))
	}
}

func TestFirstStepAndScores(t *testing.T) {
	pool := []Candidate{
		cand("seed", 0, 120, 0.5, "8A"),
		{TrackID: "near", Vector: vec(16, 0, 0.4), BPM: 121, HasBPM: true, Energy: 0.5, HasEnergy: true, Camelot: "8A"},
		{TrackID: "far", Vector: vec(16, 10, 0), BPM: 170, HasBPM: true, Energy: 0.9, HasEnergy: true, Camelot: "2B"},
	}
	got := Build(pool, Params{Count: 3, SeedTracks: []string{"seed"}})
	if len(got) != 3 {
		t.Fatalf("got %d steps", len(got))
	}
	if got[0].Transition != 1 {
		t.Errorf("first transition = %v, want 1", got[0].Transition)
	}
	if got[0].TrackID != "seed" {
		t.Errorf("first track = %s, want the seed (highest relevance)", got[0].TrackID)
	}
	for i, s := range got {
		if s.Relevance < 0 || s.Relevance > 1 {
			t.Errorf("step %d relevance %v out of range", i, s.Relevance)
		}
		if s.Transition < 0 || s.Transition > 1 {
			t.Errorf("step %d transition %v out of range", i, s.Transition)
		}
	}
}

func f(v float64) *float64 { return &v }

func ids(steps []Step) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.TrackID
	}
	return out
}

func formatInt(v int) string {
	if v == 0 {
		return "0"
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	return string(b)
}

func pathCost(pool []Candidate, seq []int) float64 {
	total := 0.0
	for i := 1; i < len(seq); i++ {
		cost, _ := transitionCost(pool[seq[i-1]], pool[seq[i]])
		total += cost
	}
	return total
}

func TestTwoOptRemovesTransitionCliff(t *testing.T) {
	pool := []Candidate{
		cand("t100", 0, 100, 0.5, "8A"),
		cand("t150", 0, 150, 0.5, "8A"),
		cand("t101", 0, 101, 0.5, "8A"),
		cand("t151", 0, 151, 0.5, "8A"),
	}
	// A deliberately bad order: 100 -> 150 -> 101 -> 151.
	bad := []int{0, 1, 2, 3}
	before := pathCost(pool, bad)
	fixed := twoOpt(pool, append([]int(nil), bad...))
	after := pathCost(pool, fixed)

	if after >= before {
		t.Fatalf("2-opt did not improve: %.3f -> %.3f (%v)", before, after, fixed)
	}
	if after > 0.60 {
		t.Errorf("2-opt result still costly: %.3f (%v)", after, fixed)
	}
}

func TestMaxCandidatesKeepsBestRelevance(t *testing.T) {
	pool := []Candidate{}
	for i := 0; i < 50; i++ {
		c := cand("t"+formatInt(i), 0, 120, 0.5, "8A")
		c.Prior = float64(i) / 100
		pool = append(pool, c)
	}
	got := Build(pool, Params{Count: 3, MaxCandidates: 5})
	if len(got) != 3 {
		t.Fatalf("got %d steps", len(got))
	}
	for _, s := range got {
		// The cap keeps the highest priors (0.45..0.49), so only t45..t49.
		if s.Prior < 0.45 {
			t.Errorf("low-prior track %s survived the cap", s.TrackID)
		}
	}
}
