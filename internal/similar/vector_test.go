package similar

import (
	"math"
	"testing"

	"soncore/internal/db"
)

func ptr(v float64) *float64 { return &v }
func ptrInt(v int) *int      { return &v }
func ptrBool(v bool) *bool   { return &v }

// features returns a plausible dance-ish track.
func features() *db.AudioFeatures {
	return &db.AudioFeatures{
		BPM:              ptr(128),
		Energy:           ptr(0.8),
		Brightness:       ptr(0.7),
		Acousticness:     ptr(0.2),
		VocalPresence:    ptr(0.5),
		LUFSIntegrated:   ptr(-9),
		DynamicRange:     ptr(8),
		SpectralCentroid: ptr(2200),
		SpectralRolloff:  ptr(4000),
		ZCR:              ptr(0.15),
		KeyIndex:         ptrInt(9),
		KeyIsMinor:       ptrBool(true),
		Peak:             ptr(0.98),
	}
}

func TestVectorIsUnitLengthAndDeterministic(t *testing.T) {
	v1, ok := Vector(features())
	if !ok {
		t.Fatal("expected a vector")
	}
	if len(v1) != Dim || Dim != db.VectorDim {
		t.Fatalf("dim = %d / %d, want %d", len(v1), Dim, db.VectorDim)
	}
	var norm float64
	for _, x := range v1 {
		norm += float64(x) * float64(x)
	}
	if math.Abs(math.Sqrt(norm)-1) > 1e-5 {
		t.Errorf("norm = %f, want 1", math.Sqrt(norm))
	}

	v2, _ := Vector(features())
	if Cosine(v1, v2) < 0.999999 {
		t.Errorf("not deterministic: %f", Cosine(v1, v2))
	}
}

func TestSimilarFeaturesRankHigherThanDistantOnes(t *testing.T) {
	base, _ := Vector(features())

	near := features()
	near.BPM = ptr(126)
	near.Energy = ptr(0.78)
	nearV, _ := Vector(near)

	far := features()
	far.BPM = ptr(72)
	far.Energy = ptr(0.15)
	far.Brightness = ptr(0.08)
	far.Acousticness = ptr(0.95)
	far.SpectralCentroid = ptr(300)
	far.SpectralRolloff = ptr(500)
	far.ZCR = ptr(0.01)
	far.LUFSIntegrated = ptr(-24)
	far.KeyIndex = ptrInt(2)
	far.KeyIsMinor = ptrBool(false)
	farV, _ := Vector(far)

	if Cosine(base, nearV) <= Cosine(base, farV) {
		t.Errorf("near (%f) should be closer than far (%f)", Cosine(base, nearV), Cosine(base, farV))
	}
	if Cosine(base, farV) > 0.9 {
		t.Errorf("far cosine = %f, expected clearly lower", Cosine(base, farV))
	}
}

func TestKeySeparation(t *testing.T) {
	base, _ := Vector(features())

	sameKey := features()
	sameKeyV, _ := Vector(sameKey)

	fifth := features()
	fifth.KeyIndex = ptrInt(4) // a fifth away
	fifthV, _ := Vector(fifth)

	relative := features()
	relative.KeyIsMinor = ptrBool(false)
	relativeV, _ := Vector(relative)

	if Cosine(base, sameKeyV) < 0.999999 {
		t.Errorf("same key cosine = %f, want 1", Cosine(base, sameKeyV))
	}
	if Cosine(base, fifthV) >= Cosine(base, sameKeyV) {
		t.Error("different key should reduce similarity")
	}
	if Cosine(base, relativeV) >= Cosine(base, sameKeyV) {
		t.Error("different mode should reduce similarity")
	}
}

func TestSkipRowProducesNoVector(t *testing.T) {
	if _, ok := Vector(&db.AudioFeatures{Analyzer: "unsupported:opus"}); ok {
		t.Error("skip row must not produce a vector")
	}
	if _, ok := Vector(nil); ok {
		t.Error("nil features must not produce a vector")
	}
	if _, ok := Vector(&db.AudioFeatures{}); ok {
		t.Error("empty features must not produce a vector")
	}
}

func TestExtremesStayFiniteAndNormalised(t *testing.T) {
	cases := []*db.AudioFeatures{
		{
			BPM: ptr(0), Energy: ptr(0), Brightness: ptr(0), Acousticness: ptr(1),
			VocalPresence: ptr(1), LUFSIntegrated: ptr(-70), DynamicRange: ptr(60),
			SpectralCentroid: ptr(0), SpectralRolloff: ptr(0), ZCR: ptr(1),
			KeyIndex: ptrInt(-3), KeyIsMinor: ptrBool(true), Peak: ptr(2),
		},
		{
			BPM: ptr(300), Energy: ptr(1), Brightness: ptr(1),
			SpectralCentroid: ptr(100000), SpectralRolloff: ptr(200000),
		},
	}
	for i, c := range cases {
		v, ok := Vector(c)
		if !ok {
			t.Fatalf("case %d: no vector", i)
		}
		var norm float64
		for _, x := range v {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				t.Fatalf("case %d: non-finite component %v", i, x)
			}
			norm += float64(x) * float64(x)
		}
		if math.Abs(math.Sqrt(norm)-1) > 1e-5 {
			t.Errorf("case %d: norm = %f", i, math.Sqrt(norm))
		}
	}
}
