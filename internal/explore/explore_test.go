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

	first := Project(inputs)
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
	second := Project(inputs)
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
	if got, want := Project(a), Project(b); len(got) != len(want) {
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
	if got := Project(nil); len(got) != 0 {
		t.Errorf("nil input returned %d points", len(got))
	}
	if got := Project([]Input{{ID: "x", Vector: nil}}); len(got) != 0 {
		t.Errorf("empty vector returned %d points", len(got))
	}

	// All identical vectors have no spread; coordinates must stay finite.
	same := Project([]Input{
		{ID: "x", Vector: vec(0.5, 0.5)},
		{ID: "y", Vector: vec(0.5, 0.5)},
	})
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
	})
	if len(mixed) != 2 {
		t.Errorf("expected the 3-d rows only, got %d points", len(mixed))
	}
}

func TestProjectKeepsMetadata(t *testing.T) {
	energy := 0.7
	got := Project([]Input{{
		ID: "t1", Vector: vec(1, 0), Title: "Song", Artist: "Act",
		AlbumID: "a1", Genre: "Pop", Key: "8A", Energy: &energy,
	}})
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
