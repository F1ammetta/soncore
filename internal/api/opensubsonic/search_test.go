package opensubsonic

import (
	"net/http"
	"net/url"
	"testing"
)

func TestNormalizeSearchQuery(t *testing.T) {
	cases := []struct{ in, want string }{
		{``, ``},
		{`""`, ``},
		{`''`, ``},
		{`*`, ``},
		{` " " `, ``},
		{`"moon"`, `moon`},
		{`'moon'`, `moon`},
		{` "moon light" `, `moon light`},
		{`moon`, `moon`},
		{`"`, `"`}, // a single quote is a real search term
		{`**`, `**`},
	}
	for _, tc := range cases {
		if got := normalizeSearchQuery(tc.in); got != tc.want {
			t.Errorf("normalizeSearchQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestSearchQuotedEmptyEnumerates is the Symfonium sync path: it asks for the
// whole library with query="" (two literal quotes). Returning nothing there is
// why a client reports "0 tracks" after a successful login.
func TestSearchQuotedEmptyEnumerates(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e) // 3 artists, 3 albums, 6 tracks

	counts := func(query string) (int, int, int) {
		path := "/rest/search3?f=json&artistCount=50&albumCount=50&songCount=50&query=" +
			url.QueryEscape(query) + "&" + authQuery()
		resp, body := e.get(t, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("query %q: status %d", query, resp.StatusCode)
		}
		env := decodeEnvelope(t, body)
		res, _ := env["searchResult3"].(map[string]any)
		asList := func(key string) int {
			if v, ok := res[key].([]any); ok {
				return len(v)
			}
			return 0
		}
		return asList("artist"), asList("album"), asList("song")
	}

	wantA, wantAl, wantS := counts("")
	if wantA == 0 || wantAl == 0 || wantS == 0 {
		t.Fatalf("truly empty query returned %d/%d/%d", wantA, wantAl, wantS)
	}

	for _, sentinel := range []string{`""`, `''`, `*`, ` " " `} {
		a, al, s := counts(sentinel)
		if a != wantA || al != wantAl || s != wantS {
			t.Errorf("query %q returned %d/%d/%d, want %d/%d/%d (the whole library)",
				sentinel, a, al, s, wantA, wantAl, wantS)
		}
	}
}
