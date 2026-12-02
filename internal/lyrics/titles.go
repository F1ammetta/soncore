package lyrics

import "strings"

// titleVariants returns the query titles to try, most specific first.
//
// Real libraries carry decorations that break exact-match lookups:
//
//	"Balada Boa (Tcherere Tchê, Tchê)"   -> "Balada Boa"
//	"Song - Remastered 2011"             -> "Song"
//	"Song feat. Someone"                 -> "Song"
//
// Providers try each variant in order.
func titleVariants(title string) []string {
	base := strings.TrimSpace(title)
	if base == "" {
		return nil
	}
	out := []string{base}
	if cleaned := stripDecorations(base); cleaned != "" && !strings.EqualFold(cleaned, base) {
		out = append(out, cleaned)
	}
	return out
}

// stripDecorations removes bracketed groups and common suffix markers.
func stripDecorations(s string) string {
	// Remove all bracketed groups, including nested-looking leftovers.
	for {
		before := s
		for _, pair := range [][2]string{
			{"(", ")"}, {"[", "]"}, {"【", "】"}, {"（", "）"},
		} {
			if i := strings.Index(s, pair[0]); i >= 0 {
				if j := strings.LastIndex(s, pair[1]); j > i {
					s = s[:i] + " " + s[j+len(pair[1]):]
				}
			}
		}
		if s == before {
			break
		}
	}

	lower := strings.ToLower(s)
	for _, marker := range []string{
		" feat. ", " feat ", " ft. ", " ft ", " featuring ",
		" - remaster", " - live", " - radio edit", " - single version",
		" - extended mix", " - album version", " - bonus track",
	} {
		if i := strings.Index(lower, marker); i > 0 {
			s = s[:i]
			break
		}
	}

	s = strings.TrimSpace(s)
	return strings.Trim(s, "-–—: ")
}
