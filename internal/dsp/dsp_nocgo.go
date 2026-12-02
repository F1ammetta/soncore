//go:build soncore_dsp && !cgo

package dsp

// Available is false when the tag is set but cgo is disabled; the Rust
// staticlib cannot be linked without cgo.
func Available() bool { return false }

func version() string { return "unavailable" }

// Analyze returns ErrUnavailable because CGO_ENABLED=0 cannot link the Rust
// staticlib.
func Analyze(path string) (Features, error) {
	return Features{}, ErrUnavailable
}
