package opensubsonic

import (
	"testing"
	"time"
)

func TestLoginLimiterBlocksAfterMax(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLoginLimiter(2, time.Minute, 1)
	l.now = func() time.Time { return now }

	key := loginKey("10.0.0.1", "Alice")
	if _, ok := l.allow(key); !ok {
		t.Fatal("first attempt should be allowed")
	}
	l.fail(key)
	l.fail(key)
	if _, ok := l.allow(key); ok {
		t.Fatal("attempt over the limit should be blocked")
	}
	// A different username shares the IP budget only if the key matches; it
	// must not, because a hostile user should not lock out everyone else.
	if _, ok := l.allow(loginKey("10.0.0.1", "bob")); !ok {
		t.Fatal("a different username must have its own budget")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := l.allow(key); !ok {
		t.Fatal("the window should expire")
	}
}

func TestTranscodeDecisionHonoursBitRateCap(t *testing.T) {
	tests := []struct {
		source, requested string
		max, sourceBR     int
		wantTarget        string
		wantTranscode     bool
	}{
		{"mp3", "", 128, 320, "mp3", true},
		{"flac", "", 128, 900, "mp3", true},
		{"mp3", "mp3", 128, 320, "mp3", true},
		{"mp3", "opus", 0, 320, "opus", true},
		{"mp3", "", 0, 320, "", false},
		{"mp3", "", 320, 320, "", false},
	}
	for _, tc := range tests {
		target, transcode, _ := transcodeDecisionFor(tc.source, tc.requested, tc.max, tc.sourceBR)
		if target != tc.wantTarget || transcode != tc.wantTranscode {
			t.Errorf("%s/%s max=%d source=%d: got (%q,%v), want (%q,%v)",
				tc.source, tc.requested, tc.max, tc.sourceBR,
				target, transcode, tc.wantTarget, tc.wantTranscode)
		}
	}
}
