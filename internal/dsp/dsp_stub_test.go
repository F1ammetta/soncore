//go:build !soncore_dsp

package dsp

import (
	"errors"
	"testing"
)

func TestStubUnavailable(t *testing.T) {
	if Available() {
		t.Fatal("Available() = true in the stub build")
	}
	if _, err := Analyze("/tmp/whatever.flac"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Analyze error = %v, want ErrUnavailable", err)
	}
	if got := Version(); got != "unavailable" {
		t.Fatalf("Version() = %q", got)
	}
}
