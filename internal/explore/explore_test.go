package explore

import (
	"math"
	"testing"
)

func vec(values ...float32) []float32 { return values }

// Two clusters that differ along one axis must separate along the first
// principal component, and their order must be stable across calls.
func TestProjectSeparatesClusters(t *testing.T) {
	inputs := []Input{
		{ID: "a1", Vector: vec(1, 0, 0.1), Title: "a1"},
		{ID: "a2", Vector: vec(0.9, 0.1, 0.05), Title: "a2"},
		{ID: "b1", Vector: vec(-1, 0, -0.1), Title: "b1"},
		{ID: "b2", Vector: vec(-0.9, -0.1, -0.05), Title: "b2"},
	}

	firstResult := Project(inputs)
	first := firstResult.Points
	if len(first) != 4 {
		t.Fatalf("points = %d", len(first))
	}
	byID := map[string]Point{}
	for _, p := range first {
		byID[p.ID] = p
	}
	// The two clusters must land on opposite sides of the first axis.
	aSide := math.Signbit(byID["a1"].X)
	bSide := math.Signbit(byID["b1"].X)
	if aSide == bSide {
		t.Errorf("clusters did not separate: A=%+v B=%+v", byID["a1"], byID["b1"])
	}
	if math.Abs(byID["a1"].X-byID["b1"].X) < 1 {
		t.Errorf("clusters are too close: A=%v B=%v", byID["a1"].X, byID["b1"].X)
	}
	// Sign convention: the dominant loading is positive, so the map cannot
	// mirror itself between builds.
	if byID["a1"].X < 0 {
		t.Errorf("dominant cluster should sit on the canonical positive side: %+v", byID["a1"])
	}

	// Deterministic: a second call must return identical coordinates.
	second := Project(inputs).Points
	for i := range first {
		if first[i].X != second[i].X || first[i].Y != second[i].Y {
			t.Fatalf("projection is not deterministic at %s: %v vs %v", first[i].ID, first[i], second[i])
		}
	}
}

// Shuffled input must not change the output: the map cannot depend on map
// iteration order, or it would reshuffle on every restart.
func TestProjectIsOrderIndependent(t *testing.T) {
	a := []Input{
		{ID: "a", Vector: vec(1, 0.2)},
		{ID: "b", Vector: vec(-1, 0.4)},
		{ID: "c", Vector: vec(0.3, -1)},
	}
	b := []Input{a[2], a[0], a[1]}
	if got, want := Project(a).Points, Project(b).Points; len(got) != len(want) {
		t.Fatalf("length mismatch")
	} else {
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("order changed the projection: %v vs %v", got[i], want[i])
			}
		}
	}
}

func TestProjectHandlesDegenerateInput(t *testing.T) {
	if got := Project(nil).Points; len(got) != 0 {
		t.Errorf("nil input returned %d points", len(got))
	}
	if got := Project([]Input{{ID: "x", Vector: nil}}).Points; len(got) != 0 {
		t.Errorf("empty vector returned %d points", len(got))
	}

	// All identical vectors have no spread; coordinates must stay finite.
	same := Project([]Input{
		{ID: "x", Vector: vec(0.5, 0.5)},
		{ID: "y", Vector: vec(0.5, 0.5)},
	}).Points
	for _, p := range same {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
			t.Fatalf("non-finite coordinates for identical vectors: %+v", p)
		}
	}

	// A mixed-width index (an embedding model swap) keeps the dominant width.
	mixed := Project([]Input{
		{ID: "a", Vector: vec(1, 0, 0)},
		{ID: "b", Vector: vec(1, 0)},
		{ID: "c", Vector: vec(0, 1, 0)},
	}).Points
	if len(mixed) != 2 {
		t.Errorf("expected the 3-d rows only, got %d points", len(mixed))
	}
}

func TestProjectKeepsMetadata(t *testing.T) {
	energy := 0.7
	result := Project([]Input{{
		ID: "t1", Vector: vec(1, 0), Title: "Song", Artist: "Act",
		AlbumID: "a1", Genre: "Pop", Key: "8A", Energy: &energy,
	}})
	got := result.Points
	if len(got) != 1 {
		t.Fatalf("points = %d", len(got))
	}
	p := got[0]
	if p.Title != "Song" || p.Artist != "Act" || p.AlbumID != "a1" || p.Genre != "Pop" || p.Key != "8A" {
		t.Errorf("metadata lost: %+v", p)
	}
	if p.Energy == nil || *p.Energy != energy {
		t.Errorf("energy lost: %+v", p.Energy)
	}

	// Coordinates are normalised into the unit square.
	for _, v := range []float64{p.X, p.Y} {
		if v < -1 || v > 1 {
			t.Errorf("coordinate outside [-1,1]: %v", v)
		}
	}
}

// A single extreme track used to shrink everyone else into a dot. Robust
// scaling must give the dense core most of the canvas.
func TestProjectRobustScaling(t *testing.T) {
	inputs := make([]Input, 0, 101)
	for i := 0; i < 100; i++ {
		inputs = append(inputs, Input{
			ID:     "core-" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
			Vector: vec(float32(0.10+float64(i%5)*0.001), 0.20),
		})
	}
	inputs = append(inputs, Input{ID: "outlier", Vector: vec(10, 0.20)})

	res := Project(inputs)
	minX, maxX := math.Inf(1), math.Inf(-1)
	var outlierX float64
	for _, p := range res.Points {
		if p.ID == "outlier" {
			outlierX = p.X
			continue
		}
		minX = math.Min(minX, p.X)
		maxX = math.Max(maxX, p.X)
	}
	if maxX-minX < 1.0 {
		t.Errorf("dense core was compressed: spread=%.3f min=%.3f max=%.3f", maxX-minX, minX, maxX)
	}
	if math.Abs(outlierX) != 1 {
		t.Errorf("outlier should clamp to the border, got %.3f", outlierX)
	}
}

func TestProjectExplainsVariance(t *testing.T) {
	inputs := []Input{
		{ID: "a1", Vector: vec(1, 0.1)},
		{ID: "a2", Vector: vec(1.1, -0.1)},
		{ID: "a3", Vector: vec(0.9, 0.05)},
		{ID: "b1", Vector: vec(-1, 0.1)},
		{ID: "b2", Vector: vec(-1.1, -0.1)},
		{ID: "b3", Vector: vec(-0.9, 0.05)},
	}
	res := Project(inputs)
	if res.Explained.X <= 0 || res.Explained.X > 1 {
		t.Errorf("PC1 explained = %v", res.Explained.X)
	}
	if res.Explained.Y < 0 || res.Explained.Y > 1 {
		t.Errorf("PC2 explained = %v", res.Explained.Y)
	}
	if res.Explained.X <= res.Explained.Y {
		t.Errorf("the dominant axis should explain more: PC1=%v PC2=%v", res.Explained.X, res.Explained.Y)
	}
	if sum := res.Explained.X + res.Explained.Y; sum > 1.0001 {
		t.Errorf("PC1+PC2 exceed 100%%: %v", sum)
	}
}

func TestProjectClustersFullVectors(t *testing.T) {
	inputs := []Input{
		{ID: "a1", Vector: vec(1, 0), Genre: "Pop"},
		{ID: "a2", Vector: vec(0.98, 0.01), Genre: "Pop, rock"},
		{ID: "b1", Vector: vec(-1, 0), Genre: "Metal"},
		{ID: "b2", Vector: vec(-0.98, -0.01), Genre: "Metal"},
		{ID: "c1", Vector: vec(0, 1), Genre: "Jazz"},
		{ID: "c2", Vector: vec(0.01, 0.98), Genre: "Jazz"},
		{ID: "d1", Vector: vec(0, -1), Genre: "Classical"},
		{ID: "d2", Vector: vec(-0.01, -0.98), Genre: "Classical"},
	}
	res := Project(inputs)
	if len(res.Clusters) < 2 {
		t.Fatalf("clusters = %d", len(res.Clusters))
	}
	seen := map[int]bool{}
	labels := map[string]bool{}
	for _, c := range res.Clusters {
		labels[c.Label] = true
		if c.Size <= 0 {
			t.Errorf("empty cluster: %+v", c)
		}
	}
	total := 0
	for _, p := range res.Points {
		if p.Cluster < 0 || p.Cluster >= len(res.Clusters) {
			t.Errorf("cluster id out of range: %+v", p)
		}
		seen[p.Cluster] = true
		total++
	}
	if total != len(inputs) {
		t.Errorf("assigned %d of %d points", total, len(inputs))
	}
	if len(labels) == 0 {
		t.Errorf("clusters have no labels")
	}
	// "Pop, rock" must collapse to the same genre bucket as "Pop".
	if !labels["Pop"] && !labels["Pop, rock"] {
		t.Errorf("expected a Pop cluster label, got %v", labels)
	}
}

func TestProjectLabelsAxes(t *testing.T) {
	inputs := make([]Input, 0, 20)
	for i := 0; i < 20; i++ {
		energy := float64(i) / 19
		inputs = append(inputs, Input{
			ID:     "t" + string(rune('a'+i)),
			Vector: vec(float32(energy), float32(1-energy)*0.01),
			Energy: &energy,
		})
	}
	res := Project(inputs)
	if res.Axes.X.Label != "energy" {
		t.Errorf("PC1 label = %q, want energy (r=%v)", res.Axes.X.Label, res.Axes.X.Correlation)
	}
	if res.Axes.X.Correlation <= 0 {
		t.Errorf("energy should correlate positively with PC1, got %v", res.Axes.X.Correlation)
	}
}

// Clusters and the reported variance must be as stable as the coordinates.
func TestProjectClusterDeterminism(t *testing.T) {
	inputs := []Input{
		{ID: "a1", Vector: vec(1, 0), Genre: "Pop"},
		{ID: "a2", Vector: vec(0.9, 0.1), Genre: "Pop"},
		{ID: "b1", Vector: vec(-1, 0), Genre: "Rock"},
		{ID: "b2", Vector: vec(-0.9, -0.1), Genre: "Rock"},
		{ID: "c1", Vector: vec(0, 1), Genre: "Jazz"},
		{ID: "c2", Vector: vec(0.1, 0.9), Genre: "Jazz"},
		{ID: "d1", Vector: vec(0, -1), Genre: "Metal"},
		{ID: "d2", Vector: vec(-0.1, -0.9), Genre: "Metal"},
	}
	a, b := Project(inputs), Project(inputs)
	if a.Explained != b.Explained {
		t.Errorf("explained variance changed: %+v vs %+v", a.Explained, b.Explained)
	}
	if len(a.Clusters) != len(b.Clusters) {
		t.Fatalf("cluster count changed: %d vs %d", len(a.Clusters), len(b.Clusters))
	}
	for i := range a.Points {
		if a.Points[i].Cluster != b.Points[i].Cluster {
			t.Fatalf("cluster changed for %s: %d vs %d", a.Points[i].ID, a.Points[i].Cluster, b.Points[i].Cluster)
		}
	}
	for i := range a.Clusters {
		if a.Clusters[i] != b.Clusters[i] {
			t.Fatalf("cluster metadata changed: %+v vs %+v", a.Clusters[i], b.Clusters[i])
		}
	}
}
