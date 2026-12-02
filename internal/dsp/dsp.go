// Package dsp is the Go binding to Soncore's Rust compute plane.
//
// The Rust crate (`rust/soncore_dsp`) is compiled to a staticlib and linked
// through cgo. Only `Analyze` crosses the boundary: it is synchronous and
// self-contained, so it is safe to call from many goroutines at once.
//
// The real binding is compiled only with `-tags soncore_dsp` so that plain
// `go build ./...` and `go test ./...` work on machines without Rust.
package dsp

import "errors"

// ErrUnavailable means the binary was built without the Rust compute plane.
var ErrUnavailable = errors.New("dsp: Rust compute plane not linked (rebuild with -tags soncore_dsp)")

// ErrUnsupported reports a container or codec the compute plane cannot decode
// (for example Opus, which symphonia 0.5 does not implement). Callers should
// record a skip rather than retry forever.
var ErrUnsupported = errors.New("dsp: unsupported format")

// Features mirrors `SoncoreAnalysis` in `rust/soncore_dsp/src/lib.rs`.
//
// Keep this struct in lockstep with the Rust one: cbindgen generates the C
// header, but nothing checks the Go mirror automatically.
type Features struct {
	// DurationMS is the track duration derived from the container, or from
	// decoded frames when the container does not declare it.
	DurationMS int64
	// SampleRate and Channels describe the original file.
	SampleRate uint32
	Channels   uint32

	BPM           float32
	BPMConfidence float32

	// KeyIndex is the pitch class 0..11 (0 = C).
	KeyIndex      int
	KeyIsMinor    bool
	KeyConfidence float32
	// Camelot is the wheel code, e.g. "8A".
	Camelot string

	// LUFS is EBU R128 integrated loudness.
	LUFS float32
	// DynamicRange is p95 - p10 frame RMS in dB.
	DynamicRange float32
	// Energy, Brightness, Acousticness and VocalPresence are 0..1.
	Energy        float32
	Brightness    float32
	Acousticness  float32
	VocalPresence float32
	// SpectralCentroid and SpectralRolloff are in Hz.
	SpectralCentroid float32
	SpectralRolloff  float32
	// ZCR is the mean zero-crossing rate per sample.
	ZCR float32
	// Peak is the absolute peak sample value.
	Peak float32
	// BandShares is the relative energy per octave band (40 Hz .. 6 kHz).
	// Values sum to ~1 and describe timbre independently of loudness.
	BandShares [dspBandCount]float32
}

// dspBandCount mirrors Rust's `dsp::BAND_COUNT`.
const dspBandCount = 8

// Version reports the Rust crate version, or "unavailable".
func Version() string {
	return version()
}
