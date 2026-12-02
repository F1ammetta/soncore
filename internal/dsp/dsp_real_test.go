//go:build soncore_dsp

package dsp

import (
	"os"
	"testing"
)

// TestAnalyzeRealFile is a real-library smoke test. It is skipped unless
// SONCORE_TEST_AUDIO points at an audio file, so CI stays hermetic:
//
//	SONCORE_TEST_AUDIO=/srv/music/some.flac go test -tags soncore_dsp ./internal/dsp
func TestAnalyzeRealFile(t *testing.T) {
	path := os.Getenv("SONCORE_TEST_AUDIO")
	if path == "" {
		t.Skip("SONCORE_TEST_AUDIO not set")
	}
	if !Available() {
		t.Fatal("Available() is false with the soncore_dsp tag")
	}

	f, err := Analyze(path)
	if err != nil {
		t.Fatalf("Analyze(%q): %v", path, err)
	}

	t.Logf("duration=%dms rate=%d ch=%d bpm=%.1f(%.2f) key=%s(%.2f) lufs=%.1f dr=%.1f energy=%.2f bright=%.2f acoustic=%.2f vocal=%.2f centroid=%.0fHz rolloff=%.0fHz zcr=%.4f peak=%.3f bands=%v",
		f.DurationMS, f.SampleRate, f.Channels,
		f.BPM, f.BPMConfidence, f.Camelot, f.KeyConfidence,
		f.LUFS, f.DynamicRange, f.Energy, f.Brightness,
		f.Acousticness, f.VocalPresence,
		f.SpectralCentroid, f.SpectralRolloff, f.ZCR, f.Peak, f.BandShares)

	var bandSum float32
	for _, b := range f.BandShares {
		if b < 0 || b > 1 {
			t.Errorf("band share out of range: %v", f.BandShares)
			break
		}
		bandSum += b
	}
	if bandSum < 0.98 || bandSum > 1.02 {
		t.Errorf("band shares sum to %f, want ~1", bandSum)
	}

	if f.DurationMS <= 0 {
		t.Errorf("duration_ms = %d, want > 0", f.DurationMS)
	}
	if f.SampleRate == 0 {
		t.Error("sample_rate = 0")
	}
	if f.LUFS > 1 || f.LUFS < -70 {
		t.Errorf("lufs = %f, want -70..1", f.LUFS)
	}
	if f.KeyIndex < 0 || f.KeyIndex > 11 {
		t.Errorf("key_index = %d, want 0..11", f.KeyIndex)
	}
	if len(f.Camelot) < 2 || len(f.Camelot) > 3 {
		t.Errorf("camelot = %q, want 2-3 chars", f.Camelot)
	}
	for _, v := range []struct {
		name string
		val  float32
	}{
		{"energy", f.Energy},
		{"brightness", f.Brightness},
		{"acousticness", f.Acousticness},
		{"vocal_presence", f.VocalPresence},
	} {
		if v.val < 0 || v.val > 1 {
			t.Errorf("%s = %f, want 0..1", v.name, v.val)
		}
	}
}

// TestAnalyzeMissingFile ensures decode errors come back as errors, not panics.
func TestAnalyzeMissingFile(t *testing.T) {
	if !Available() {
		t.Skip("compute plane not linked")
	}
	if _, err := Analyze("/nonexistent/soncore-test.flac"); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

func TestVersion(t *testing.T) {
	if got := Version(); got == "" || got == "unavailable" {
		t.Fatalf("Version() = %q", got)
	}
}
