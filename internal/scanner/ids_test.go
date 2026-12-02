package scanner

import (
	"strings"
	"testing"
)

// Library ids end up in D-Bus object paths on Linux clients (Feishin registers
// `track/<id>` for MPRIS), so they must be [A-Za-z0-9_]* and start with a
// letter. They stay deterministic: the same key always yields the same id.
func TestStableID(t *testing.T) {
	cases := []struct{ prefix, key string }{
		{"r", "soncore:artist:ado"},
		{"a", "soncore:album:masiwei\x00the lottery"},
		{"t", "soncore:track:ado/01.flac"},
	}
	for _, tc := range cases {
		id := stableID(tc.prefix, tc.key)
		if !strings.HasPrefix(id, tc.prefix) {
			t.Errorf("%q missing prefix %q", id, tc.prefix)
		}
		if len(id) != 33 {
			t.Errorf("%q length = %d, want 33", id, len(id))
		}
		if strings.Contains(id, "-") {
			t.Errorf("%q contains a hyphen", id)
		}
		if id[0] < 'a' || id[0] > 'z' {
			t.Errorf("%q does not start with a letter", id)
		}
		for _, r := range id[1:] {
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
				t.Errorf("%q has a non-hex character %q", id, r)
			}
		}
		if again := stableID(tc.prefix, tc.key); again != id {
			t.Errorf("not deterministic: %q vs %q", id, again)
		}
	}
	if stableID("t", "a") == stableID("t", "b") {
		t.Error("different keys produced the same id")
	}
}

func TestLibraryIDsAreDistinctPerKind(t *testing.T) {
	if artistID("Ado") == albumID("Ado", "Kyougen") {
		t.Fatal("artist and album ids collided")
	}
	if artistID("Ado") != artistID("  ADO ") {
		t.Fatal("artist id is not case/space normalised")
	}
}
