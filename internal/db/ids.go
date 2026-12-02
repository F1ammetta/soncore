package db

import (
	"strings"

	"github.com/google/uuid"
)

// Ids are opaque strings, but their *shape* matters: Linux clients put them in
// D-Bus object paths (Feishin registers one MPRIS track object per song), and a
// D-Bus path element may only contain [A-Za-z0-9_] and must not begin with a
// digit. A hyphenated UUID — "03686c18-d8d8-…" — is illegal there, and the
// client's bus connection is dropped with "invalid body" when it tries.
//
// So every id is encoded as one type letter plus 32 hex characters:
//
//	t03686c18d8d85bbf8685f6413e2b3d4b   track
//	a…  album   r… artist   p… playlist   m… mix   i… radio   c… chat
//
// Library ids stay deterministic (UUIDv5 of a stable key, see the scanner);
// the letters are only a prefix.

// NewID returns a random id of the given kind, e.g. NewID("p") for a playlist.
func NewID(prefix string) string {
	return prefix + strings.ReplaceAll(uuid.NewString(), "-", "")
}

// IsSafeID reports whether id can be embedded in a D-Bus object path element
// and in a URL path without escaping.
func IsSafeID(id string) bool {
	if id == "" {
		return false
	}
	for i, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
