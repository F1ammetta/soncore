// Package explore projects the library into two dimensions for the acoustic
// map.
//
// The map is a client-facing view of the same vectors kNN already uses: two
// principal components of the (centred) feature vectors, computed by power
// iteration. It is deliberately deterministic — a fixed starting vector and a
// fixed iteration count — so the map does not reshuffle between page loads,
// which would make it useless for spatial memory.
//
// PCA-2 is a lossy shadow of a high-dimensional space. The map reports how
// much of the variance the two axes keep, labels the axes with the features
// they correlate with, and clusters the full vectors so the eye has regions to
// hold on to.
package explore

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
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
	BPM     *float64
	// Brightness, Acousticness, VocalPresence and Loudness only feed the axis
	// labels; they are not part of the projection.
	Brightness    *float64
	Acousticness  *float64
	VocalPresence *float64
	Loudness      *float64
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
	Cluster int      `json:"c"`
}

// Axis describes what a principal component correlates with. An empty Label
// means no analysed feature was a useful predictor; the UI then calls it PC1
// or PC2.
type Axis struct {
	Label       string  `json:"label,omitempty"`
	Correlation float64 `json:"correlation,omitempty"`
}

// Axes labels the two map directions.
type Axes struct {
	X Axis `json:"x"`
	Y Axis `json:"y"`
}

// Cluster is a region of the full vector space, labelled by its most common
// genre (or artist). Points carry the same ID in Point.Cluster.
type Cluster struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
	Size  int    `json:"size"`
}

// Explained is the fraction of total variance kept by each component.
type Explained struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Result is the projection plus the context that keeps it honest.
type Result struct {
	Points    []Point
	Explained Explained
	Axes      Axes
	Clusters  []Cluster
}

// iterations is fixed so the projection is reproducible. Power iteration
// converges fast on audio features; 64 passes is well past the point where the
// vectors stop changing.
const iterations = 64

// clusterIterations bounds k-means; 12 passes are enough at this scale and
// keep the projection comfortably under a second.
const clusterIterations = 12

// Project returns at most one point per vector, in a deterministic order.
//
// Tracks are sorted by id first, so the input map order (Go randomises it)
// cannot influence the result: the coordinates must be identical for identical
// libraries on every request and every restart.
func Project(inputs []Input) Result {
	res, _ := ProjectContext(context.Background(), inputs)
	return res
}

// ProjectContext is Project with cancellation checks between the heavy phases.
func ProjectContext(ctx context.Context, inputs []Input) (Result, error) {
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
		return Result{Points: []Point{}}, nil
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
	if len(items) == 0 {
		return Result{Points: []Point{}}, nil
	}

	// Centre. The vectors are already unit-length, but the mean is not zero.
	mean := make([]float64, dim)
	for k, in := range items {
		if k%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
		}
		for i, v := range in.Vector {
			mean[i] += float64(v)
		}
	}
	for i := range mean {
		mean[i] /= float64(len(items))
	}

	centered := make([][]float64, len(items))
	var totalVariance float64
	for k, in := range items {
		if k%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
		}
		row := make([]float64, dim)
		for i, v := range in.Vector {
			row[i] = float64(v) - mean[i]
			totalVariance += row[i] * row[i]
		}
		centered[k] = row
	}

	// First principal component.
	c1 := principal(centered, nil)
	// Second: deflate the first component out of every row, then iterate again.
	deflated := make([][]float64, len(centered))
	for k, row := range centered {
		if k%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
		}
		projection := dot(row, c1)
		out := make([]float64, dim)
		for i := range row {
			out[i] = row[i] - projection*c1[i]
		}
		deflated[k] = out
	}
	c2 := principal(deflated, c1)

	rawX := make([]float64, len(items))
	rawY := make([]float64, len(items))
	var varianceX, varianceY float64
	for k := range items {
		rawX[k] = dot(centered[k], c1)
		rawY[k] = dot(deflated[k], c2)
		varianceX += rawX[k] * rawX[k]
		varianceY += rawY[k] * rawY[k]
	}

	// Cluster the full vectors, not the 2D shadow: the eye can then use the
	// regions even where PCA-2 folds two sounds onto the same spot.
	clusters := clusterCount(len(items))
	assign := kmeans(centered, clusters)
	clusterInfo := clusterLabels(items, assign)

	// Axis labels come from the raw scores, before robust scaling. If both
	// components correlate most with the same feature, keep it on the stronger
	// axis and use the next best feature for the other, so the two directions
	// do not read as the same thing.
	axes := bestAxes(rawX, rawY, items)

	// Robust scaling keeps the dense core readable; two percent of points at
	// each end are clamped to the border instead of shrinking everyone else.
	scaleAxis(rawX)
	scaleAxis(rawY)

	out := make([]Point, len(items))
	for k, in := range items {
		out[k] = Point{
			ID:      in.ID,
			X:       round4(rawX[k]),
			Y:       round4(rawY[k]),
			Title:   in.Title,
			Artist:  in.Artist,
			AlbumID: in.AlbumID,
			Genre:   in.Genre,
			Key:     in.Key,
			Energy:  in.Energy,
			Cluster: assign[k],
		}
	}
	return Result{
		Points: out,
		Explained: Explained{
			X: explained(varianceX, totalVariance),
			Y: explained(varianceY, totalVariance),
		},
		Axes:     axes,
		Clusters: clusterInfo,
	}, nil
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

// scaleAxis maps the 2nd–98th percentile to [-1, 1] and clamps the rest.
//
// Dividing by the single largest absolute value lets one outlier squeeze the
// dense core into a sliver of the canvas. Percentile clipping spends the
// canvas on the data, which is what makes the map legible; the handful of
// outliers remain visible at the border.
func scaleAxis(values []float64) {
	if len(values) == 0 {
		return
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	lo := quantile(sorted, 0.02)
	hi := quantile(sorted, 0.98)
	if hi-lo < 1e-9 {
		// Degenerate spread: fall back to max-abs so the map stays finite.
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
			values[i] = clamp(values[i]/max, -1, 1)
		}
		return
	}
	mid := (lo + hi) / 2
	half := (hi - lo) / 2
	for i := range values {
		values[i] = clamp((values[i]-mid)/half, -1, 1)
	}
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// explained returns the fraction of total variance captured by one component.
func explained(part, total float64) float64 {
	if total < 1e-12 {
		return 0
	}
	return clamp(part/total, 0, 1)
}

// bestAxes labels both components, avoiding the same feature on both axes
// when there is a reasonable alternative.
func bestAxes(X, Y []float64, items []Input) Axes {
	xCandidates := featureCorrelations(X, items)
	yCandidates := featureCorrelations(Y, items)
	x := strongest(xCandidates, "")
	y := strongest(yCandidates, "")
	if x.Label != "" && x.Label == y.Label {
		if math.Abs(x.Correlation) >= math.Abs(y.Correlation) {
			y = strongest(yCandidates, x.Label)
		} else {
			x = strongest(xCandidates, y.Label)
		}
	}
	return Axes{X: x, Y: y}
}

// featureCorrelations returns one candidate per analysed descriptor.
func featureCorrelations(scores []float64, items []Input) []Axis {
	features := []struct {
		label string
		get   func(Input) *float64
	}{
		{"energy", func(in Input) *float64 { return in.Energy }},
		{"tempo", func(in Input) *float64 { return in.BPM }},
		{"brightness", func(in Input) *float64 { return in.Brightness }},
		{"acousticness", func(in Input) *float64 { return in.Acousticness }},
		{"vocals", func(in Input) *float64 { return in.VocalPresence }},
		{"loudness", func(in Input) *float64 { return in.Loudness }},
	}
	out := make([]Axis, 0, len(features))
	for _, f := range features {
		xs := make([]float64, 0, len(items))
		ys := make([]float64, 0, len(items))
		for i, in := range items {
			if v := f.get(in); v != nil {
				xs = append(xs, scores[i])
				ys = append(ys, *v)
			}
		}
		out = append(out, Axis{Label: f.label, Correlation: pearson(xs, ys)})
	}
	return out
}

// strongest picks the largest absolute correlation, optionally excluding a
// feature already used by the other axis.
func strongest(candidates []Axis, exclude string) Axis {
	best := Axis{}
	for _, c := range candidates {
		if c.Label == exclude {
			continue
		}
		if math.Abs(c.Correlation) > math.Abs(best.Correlation) {
			best = c
		}
	}
	if math.Abs(best.Correlation) < 0.15 {
		return Axis{}
	}
	return best
}

// pearson returns the Pearson correlation of two equal-length series. A
// series with no variance yields 0.
func pearson(xs, ys []float64) float64 {
	n := len(xs)
	if n == 0 || n != len(ys) {
		return 0
	}
	var mx, my float64
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= float64(n)
	my /= float64(n)
	var cov, vx, vy float64
	for i := range xs {
		dx := xs[i] - mx
		dy := ys[i] - my
		cov += dx * dy
		vx += dx * dx
		vy += dy * dy
	}
	if vx < 1e-12 || vy < 1e-12 {
		return 0
	}
	return cov / math.Sqrt(vx*vy)
}

// clusterCount keeps the number of regions small enough for a legend.
func clusterCount(n int) int {
	if n <= 1 {
		return 1
	}
	k := int(math.Round(math.Sqrt(float64(n) / 20)))
	if k < 4 {
		k = 4
	}
	if k > 12 {
		k = 12
	}
	if k > n {
		k = n
	}
	return k
}

// kmeans is a deterministic k-means: farthest-first initialisation from the
// lexicographically first point, then a fixed number of Lloyd passes. It runs
// on the full vectors, where the clusters are actually separated.
func kmeans(rows [][]float64, k int) []int {
	n := len(rows)
	if n == 0 {
		return nil
	}
	if k > n {
		k = n
	}
	dim := len(rows[0])

	centroids := make([][]float64, 0, k)
	centroids = append(centroids, clone(rows[0]))
	minDist := make([]float64, n)
	for i := range minDist {
		minDist[i] = math.Inf(1)
	}
	for len(centroids) < k {
		last := centroids[len(centroids)-1]
		best, bestDist := -1, -1.0
		for i, row := range rows {
			d := distance2(row, last)
			if d < minDist[i] {
				minDist[i] = d
			}
			if minDist[i] > bestDist {
				bestDist, best = minDist[i], i
			}
		}
		if best < 0 || bestDist <= 1e-18 {
			break
		}
		centroids = append(centroids, clone(rows[best]))
	}
	k = len(centroids)

	assign := make([]int, n)
	for i := range assign {
		assign[i] = -1
	}
	for iter := 0; iter < clusterIterations; iter++ {
		counts := make([]int, k)
		sums := make([][]float64, k)
		for c := range sums {
			sums[c] = make([]float64, dim)
		}
		changed := false
		for i, row := range rows {
			best, bestDist := 0, math.Inf(1)
			for c, cen := range centroids {
				if d := distance2(row, cen); d < bestDist {
					bestDist, best = d, c
				}
			}
			if assign[i] != best {
				assign[i] = best
				changed = true
			}
			counts[best]++
			for j, v := range row {
				sums[best][j] += v
			}
		}
		for c := range centroids {
			if counts[c] == 0 {
				continue
			}
			for j := range centroids[c] {
				centroids[c][j] = sums[c][j] / float64(counts[c])
			}
		}
		if !changed {
			break
		}
	}
	for i := range assign {
		if assign[i] < 0 {
			assign[i] = 0
		}
	}
	return assign
}

func clusterLabels(items []Input, assign []int) []Cluster {
	if len(assign) == 0 {
		return []Cluster{}
	}
	k := 0
	for _, a := range assign {
		if a+1 > k {
			k = a + 1
		}
	}
	info := make([]Cluster, k)
	for c := range info {
		info[c] = Cluster{ID: c, Label: fmt.Sprintf("Cluster %d", c+1)}
	}
	genres := make([]map[string]int, k)
	artists := make([]map[string]int, k)
	for c := range genres {
		genres[c] = make(map[string]int)
		artists[c] = make(map[string]int)
	}
	for i, in := range items {
		c := assign[i]
		if c < 0 || c >= k {
			continue
		}
		info[c].Size++
		if g := genreKey(in.Genre); g != "" {
			genres[c][g]++
		}
		if a := strings.TrimSpace(in.Artist); a != "" {
			artists[c][a]++
		}
	}
	for c := range info {
		keys := topKeys(genres[c], 2)
		switch {
		case len(keys) == 0:
			if a := topKeys(artists[c], 1); len(a) > 0 {
				info[c].Label = a[0]
			}
		case len(keys) == 1:
			info[c].Label = keys[0]
		default:
			info[c].Label = keys[0]
			// Two clusters can share a broad genre ("Rock"); the second genre
			// makes the legend useful instead of showing "Rock" twice.
			if genres[c][keys[1]] >= 2 && genres[c][keys[1]]*5 >= genres[c][keys[0]] {
				info[c].Label += " · " + keys[1]
			}
		}
	}
	// Guarantee unique labels; the legend is keyed by name in the reader's
	// head, so two "Pop" chips would be worse than a longer label.
	used := make(map[string]bool, len(info))
	for c := range info {
		label := info[c].Label
		if used[label] {
			if a := topKeys(artists[c], 1); len(a) > 0 {
				candidate := label + " · " + a[0]
				if !used[candidate] {
					label = candidate
				}
			}
		}
		if used[label] {
			label = fmt.Sprintf("%s #%d", label, c+1)
		}
		info[c].Label = label
		used[label] = true
	}
	sort.Slice(info, func(i, j int) bool {
		if info[i].Size != info[j].Size {
			return info[i].Size > info[j].Size
		}
		return info[i].ID < info[j].ID
	})
	return info
}

// genreKey collapses "Pop, rock" and "Pop" to the same bucket so the genre
// legend does not splinter into confetti.
func genreKey(genre string) string {
	genre = strings.TrimSpace(genre)
	if genre == "" {
		return ""
	}
	if i := strings.IndexAny(genre, ",;/"); i >= 0 {
		genre = strings.TrimSpace(genre[:i])
	}
	return genre
}

func topKeys(counts map[string]int, limit int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	// Ties break on the label, never on map iteration order.
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

func clone(v []float64) []float64 {
	out := make([]float64, len(v))
	copy(out, v)
	return out
}

func distance2(a, b []float64) float64 {
	var sum float64
	for i := range a {
		d := a[i] - b[i]
		sum += d * d
	}
	return sum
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

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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
