// Package explore projects the library into two dimensions for the acoustic
// map.
//
// The map is a client-facing view of the same vectors kNN already uses: two
// principal components of the (centred) feature vectors, computed by power
// iteration. It is deliberately deterministic — a fixed starting vector and a
// fixed iteration count — so the map does not reshuffle between page loads,
// which would make it useless for spatial memory.
package explore

import (
	"math"
	"sort"
)

// Input is one track that has a vector.
type Input struct {
	ID      string
	Vector  []float32
	Title   string
	Artist  string
	AlbumID string
	Genre   string
	Key     string
	Energy  *float64
}

// Point is one track on the map. Coordinates are normalised to [-1, 1].
type Point struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	// Short JSON keys: two thousand points make the field names the bulk of
	// the payload.
	Title   string   `json:"t,omitempty"`
	Artist  string   `json:"a,omitempty"`
	AlbumID string   `json:"al,omitempty"`
	Genre   string   `json:"g,omitempty"`
	Key     string   `json:"k,omitempty"`
	Energy  *float64 `json:"e,omitempty"`
}

// iterations is fixed so the projection is reproducible. Power iteration
// converges fast on audio features; 64 passes is well past the point where the
// vectors stop changing.
const iterations = 64

// Project returns at most one point per vector, in a deterministic order.
//
// Tracks are sorted by id first, so the input map order (Go randomises it)
// cannot influence the result: the coordinates must be identical for identical
// libraries on every request and every restart.
func Project(inputs []Input) []Point {
	// Drop empty vectors and fix an order.
	items := make([]Input, 0, len(inputs))
	for _, in := range inputs {
		if len(in.Vector) == 0 || !finite(in.Vector) {
			continue
		}
		items = append(items, in)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	if len(items) == 0 {
		return []Point{}
	}

	dim := len(items[0].Vector)
	// Keep only vectors of equal width; a mixed index means the embedding
	// model changed and the old rows were supposed to be dropped.
	filtered := items[:0]
	for _, in := range items {
		if len(in.Vector) == dim {
			filtered = append(filtered, in)
		}
	}
	items = filtered

	// Centre. The vectors are already unit-length, but the mean is not zero.
	mean := make([]float64, dim)
	for _, in := range items {
		for i, v := range in.Vector {
			mean[i] += float64(v)
		}
	}
	for i := range mean {
		mean[i] /= float64(len(items))
	}

	centered := make([][]float64, len(items))
	for k, in := range items {
		row := make([]float64, dim)
		for i, v := range in.Vector {
			row[i] = float64(v) - mean[i]
		}
		centered[k] = row
	}

	// First principal component.
	c1 := principal(centered, nil)
	// Second: deflate the first component out of every row, then iterate again.
	deflated := make([][]float64, len(centered))
	for k, row := range centered {
		projection := dot(row, c1)
		out := make([]float64, dim)
		for i := range row {
			out[i] = row[i] - projection*c1[i]
		}
		deflated[k] = out
	}
	c2 := principal(deflated, c1)

	xs := make([]float64, len(items))
	ys := make([]float64, len(items))
	for k := range items {
		xs[k] = dot(centered[k], c1)
		ys[k] = dot(deflated[k], c2)
	}
	scaleAxis(xs)
	scaleAxis(ys)

	out := make([]Point, len(items))
	for k, in := range items {
		out[k] = Point{
			ID:      in.ID,
			X:       round4(xs[k]),
			Y:       round4(ys[k]),
			Title:   in.Title,
			Artist:  in.Artist,
			AlbumID: in.AlbumID,
			Genre:   in.Genre,
			Key:     in.Key,
			Energy:  in.Energy,
		}
	}
	return out
}

// principal runs power iteration on the row matrix. `avoid`, when set, is
// projected out again on every pass, which keeps the second component
// orthogonal to the first even after floating-point drift.
func principal(rows [][]float64, avoid []float64) []float64 {
	dim := len(rows[0])
	v := make([]float64, dim)
	// A fixed, data-independent start: deterministic and not orthogonal to
	// the dominant direction by construction (sin is aperiodic on integers).
	for i := range v {
		v[i] = math.Sin(float64(i)*12.9898 + 4.1414)
	}
	normalise(v)

	next := make([]float64, dim)
	for iter := 0; iter < iterations; iter++ {
		for i := range next {
			next[i] = 0
		}
		for _, row := range rows {
			p := dot(row, v)
			for i, x := range row {
				next[i] += p * x
			}
		}
		if avoid != nil {
			p := dot(next, avoid)
			for i := range next {
				next[i] -= p * avoid[i]
			}
		}
		if norm(next) < 1e-12 {
			return canonicalSign(v)
		}
		normalise(next)
		copy(v, next)
	}
	return canonicalSign(v)
}

// canonicalSign fixes the otherwise arbitrary sign of a principal component:
// the largest-magnitude loading is always positive. Without it, a rebuild could
// mirror the whole map and users would lose their spatial memory of it.
func canonicalSign(v []float64) []float64 {
	best := 0
	for i := range v {
		if math.Abs(v[i]) > math.Abs(v[best]) {
			best = i
		}
	}
	if v[best] < 0 {
		for i := range v {
			v[i] = -v[i]
		}
	}
	return v
}

// scaleAxis maps values to [-1, 1] by the largest absolute value, so the map
// keeps the shape of the projection instead of stretching outliers.
func scaleAxis(values []float64) {
	max := 0.0
	for _, v := range values {
		if a := math.Abs(v); a > max {
			max = a
		}
	}
	if max < 1e-12 {
		return
	}
	for i := range values {
		values[i] = values[i] / max
	}
}

func dot(a, b []float64) float64 {
	var sum float64
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func norm(v []float64) float64 { return math.Sqrt(dot(v, v)) }

func normalise(v []float64) {
	n := norm(v)
	if n < 1e-12 {
		return
	}
	for i := range v {
		v[i] /= n
	}
}

func finite(v []float32) bool {
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
