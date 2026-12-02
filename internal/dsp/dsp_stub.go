//go:build !soncore_dsp

package dsp

// Available reports whether the real compute plane is linked. False here: the
// stub build never analyzes anything.
func Available() bool { return false }

func version() string { return "unavailable" }

// Analyze always returns ErrUnavailable in the stub build.
func Analyze(path string) (Features, error) {
	return Features{}, ErrUnavailable
}
