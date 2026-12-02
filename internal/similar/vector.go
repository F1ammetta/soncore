// Package similar turns per-track audio features into the fixed-width vector
// stored in track_vectors.
//
// This is a deliberate Go-side projection, not a Rust DSP kernel: it is a
// handful of clamps and a normalisation over ~14 numbers per track, run once
// per analysis. Keeping it in Go means the vector recipe can change without
// rebuilding the staticlib.
//
// The vector is unit-length, so sqlite-vec's L2 distance maps monotonically to
// cosine similarity (see db.DistanceToSimilarity).
package similar

import (
	"math"

	"soncore/internal/db"
)

// Dim is the vector width. It must match db.VectorDim and the migration.
const Dim = 22

// weights bias the feature space before normalisation. Cosine similarity is
// invariant to uniform scaling but not to per-dimension scaling, so these are
// how the model says "timbre matters more than peak".
var weights = [Dim]float32{
	1.00, // tempo
	1.20, // energy
	1.00, // brightness
	1.00, // acousticness
	0.70, // vocal presence
	0.80, // loudness
	0.50, // dynamic range
	0.80, // spectral centroid
	0.50, // spectral rolloff
	0.60, // zero-crossing rate
	0.90, // key cosine
	0.90, // key sine
	0.60, // major/minor
	0.20, // peak
	// Octave-band timbre. Weighted highest of the low-level descriptors
	// because it is the only dimension that separates two equally loud,
	// equally bright tracks from different genres.
	1.30, 1.30, 1.30, 1.30, 1.30, 1.30, 1.30, 1.30,
}

// bandCount mirrors the DSP kernel's octave-band count.
const bandCount = 8

// Vector projects features into the kNN space.
//
// ok is false when the row carries no usable signal (for example an
// "unsupported:<ext>" skip row), in which case the caller should not store a
// vector rather than polluting the index with a zero point.
func Vector(f *db.AudioFeatures) ([]float32, bool) {
	raw, ok := Components(f)
	if !ok {
		return nil, false
	}

	var norm float64
	for i := range raw {
		norm += raw[i] * raw[i] * float64(weights[i]*weights[i])
	}
	norm = math.Sqrt(norm)
	if norm < 1e-6 {
		return nil, false
	}

	out := make([]float32, Dim)
	for i := range raw {
		out[i] = float32(raw[i] * float64(weights[i]) / norm)
	}
	return out, true
}

// names is the human-readable label of each component, in vector order.
var names = [Dim]string{
	"tempo", "energy", "brightness", "acousticness", "vocal_presence",
	"loudness", "dynamic_range", "centroid", "rolloff", "zcr",
	"key_cos", "key_sin", "mode", "peak",
	"band_0_80", "band_80_160", "band_160_320", "band_320_640",
	"band_640_1280", "band_1280_2560", "band_2560_5120", "band_5120_6000",
}

// Names returns the label of every vector dimension, in order.
func Names() [Dim]string { return names }

// Components returns the raw, pre-weight projection. Unlike Vector, these are
// the numbers a human can reason about ("tempo = -0.84" means ~67 BPM), which
// is what the inspection endpoint exposes.
func Components(f *db.AudioFeatures) ([Dim]float64, bool) {
	var zero [Dim]float64
	if f == nil {
		return zero, false
	}
	if f.BPM == nil && f.Energy == nil && f.Brightness == nil {
		return zero, false
	}

	bpm := 120.0
	if f.BPM != nil {
		bpm = *f.BPM
	}

	keyCos, keySin, mode := 0.0, 0.0, 0.0
	if f.KeyIndex != nil {
		angle := 2 * math.Pi * float64(*f.KeyIndex) / 12
		keyCos = math.Cos(angle)
		keySin = math.Sin(angle)
	}
	if f.KeyIsMinor != nil {
		if *f.KeyIsMinor {
			mode = 1
		} else {
			mode = -1
		}
	}

	raw := [Dim]float64{
		clamp(math.Log2(bpm/120), -1, 1),
		bipolar(value(f.Energy)),
		bipolar(value(f.Brightness)),
		bipolar(value(f.Acousticness)),
		bipolar(value(f.VocalPresence)),
		2*clamp((value(f.LUFSIntegrated)+24)/24, 0, 1) - 1,
		bipolar(clamp(value(f.DynamicRange)/20, 0, 1)),
		clamp(math.Log2(math.Max(value(f.SpectralCentroid), 100)/1000)/3, -1, 1),
		clamp(math.Log2(math.Max(value(f.SpectralRolloff), 200)/2000)/3, -1, 1),
		bipolar(clamp(value(f.ZCR)/0.25, 0, 1)),
		keyCos,
		keySin,
		mode,
		bipolar(clamp(value(f.Peak), 0, 1)),
	}

	// Octave bands: log-ratio against a uniform distribution (1/8), so a band
	// carrying 4x its "fair share" saturates at +1 and 4x less at -1.
	uniform := 1.0 / float64(bandCount)
	for i := 0; i < bandCount && i < len(f.BandShares); i++ {
		raw[14+i] = clamp(math.Log2(math.Max(f.BandShares[i], 1e-6)/uniform)/2, -1, 1)
	}
	return raw, true
}

// Cosine returns the cosine similarity of two unit vectors.
func Cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

func value(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// bipolar maps 0..1 to -1..1 so the origin is "neutral" rather than "quiet".
func bipolar(v float64) float64 { return 2*clamp(v, 0, 1) - 1 }

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
