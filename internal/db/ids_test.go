package db

import (
	"strings"
	"testing"
)

func TestNewIDIsClientSafe(t *testing.T) {
	for _, prefix := range []string{"p", "m", "i", "c", "e"} {
		id := NewID(prefix)
		if !strings.HasPrefix(id, prefix) || len(id) != 33 {
			t.Fatalf("%s id = %q", prefix, id)
		}
		if !IsSafeID(id) {
			t.Errorf("NewID(%q) = %q is not safe", prefix, id)
		}
		for _, r := range id {
			if r == '-' {
				t.Fatalf("hyphen in id %q", id)
			}
		}
	}
}

// A D-Bus object path element may only contain [A-Za-z0-9_] and must not begin
// with a digit. Feishin builds `track/<song id>` for MPRIS, and the broker
// disconnects the whole client when the path is illegal.
func TestIsSafeID(t *testing.T) {
	cases := []struct {
		id   string
		safe bool
	}{
		{"t003a8610404d5aa8a6cbbe8e24063c3f", true},
		{"p04742b35d3c74d77915fb7bf889ebaf2", true},
		{"1abc", false}, // cannot start with a digit
		{"03686c18-d8d8-5bbf-8685-f6413e2b3d4b", false}, // hyphenated UUID
		{"", false},
		{"t-1", false},
		{"t 1", false},
		{"_private", true},
	}
	for _, tc := range cases {
		if got := IsSafeID(tc.id); got != tc.safe {
			t.Errorf("IsSafeID(%q) = %v, want %v", tc.id, got, tc.safe)
		}
	}
}

func TestDeterministicPlaylistIDIsSafe(t *testing.T) {
	a := DeterministicPlaylistID("user-1", "cluster", "Mix 1")
	b := DeterministicPlaylistID("user-1", "cluster", "Mix 1")
	if a != b {
		t.Fatal("playlist id is not deterministic")
	}
	if !strings.HasPrefix(a, "p") || !IsSafeID(a) {
		t.Fatalf("playlist id = %q", a)
	}
	if DeterministicPlaylistID("user-1", "cluster", "Mix 2") == a {
		t.Fatal("different keys produced the same id")
	}
}
