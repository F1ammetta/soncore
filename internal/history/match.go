package history

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Candidate is the slice of a library track the matcher needs.
type Candidate struct {
	TrackID string
	Title   string
	Artist  string
	Album   string
}

// Confidence records how a play was resolved to a library track.
type Confidence int

const (
	// NoMatch means nothing in the library corresponds to the play.
	NoMatch Confidence = iota
	// AliasMatch means the title matched and one participant of the artist
	// credit matched: the export credits "Artist" where the library tags
	// "Artist feat. X".
	AliasMatch
	// ExactMatch means the title and the whole artist credit matched.
	ExactMatch
)

// Matcher resolves exported plays to library tracks.
//
// Matching is deliberately conservative: a title match alone is not enough.
// An export of a large listening history is full of songs the library does not
// have, and Last.fm's titles repeat across artists ("Supernatural" by NewJeans
// and by ITZY, "CRAZY" by LE SSERAFIM and "Crazy" by Gnarls Barkley). Attaching
// those plays to the wrong track would teach the recommenders a false taste,
// which is worse than importing fewer plays.
type Matcher struct {
	exact  map[string][]Candidate
	alias  map[string][]Candidate
	titles map[string]int
}

// NewMatcher indexes the catalogue by (title, artist credit).
func NewMatcher(cands []Candidate) *Matcher {
	m := &Matcher{
		exact:  make(map[string][]Candidate, len(cands)),
		alias:  make(map[string][]Candidate, len(cands)*2),
		titles: make(map[string]int, len(cands)),
	}
	for _, c := range cands {
		title := titleKey(c.Title)
		if title == "" {
			continue
		}
		k := pairKey(title, normalize(c.Artist))
		m.exact[k] = append(m.exact[k], c)
		for _, a := range artistAliases(c.Artist) {
			k := pairKey(title, a)
			m.alias[k] = append(m.alias[k], c)
		}
		m.titles[title]++
	}
	return m
}

// Match resolves one exported play. It returns the matched track and how sure
// the match is; NoMatch means the play must be skipped.
func (m *Matcher) Match(p Play) (Candidate, Confidence) {
	title := titleKey(p.Title)
	if title == "" {
		return Candidate{}, NoMatch
	}

	if list := m.exact[pairKey(title, normalize(p.Artist))]; len(list) > 0 {
		return pick(list, p.Album), ExactMatch
	}

	var pool []Candidate
	seen := make(map[string]bool)
	for _, a := range artistAliases(p.Artist) {
		for _, c := range m.alias[pairKey(title, a)] {
			if seen[c.TrackID] {
				continue
			}
			seen[c.TrackID] = true
			pool = append(pool, c)
		}
	}
	if len(pool) == 0 {
		return Candidate{}, NoMatch
	}
	return pick(pool, p.Album), AliasMatch
}

// TitleMatches reports whether any library track carries this title, ignoring
// the artist. It exists for the import report: a title-only hit is a song the
// library probably has under a different artist credit, and showing the count
// keeps a low match rate explainable.
func (m *Matcher) TitleMatches(title string) bool {
	return m.titles[titleKey(title)] > 0
}

// pick narrows several library rows that share a title and artist credit —
// duplicate editions of one song. The album settles most of them; the rest fall
// back to the lowest id so repeated imports stay deterministic.
func pick(list []Candidate, album string) Candidate {
	if len(list) == 1 {
		return list[0]
	}
	if want := normalize(album); want != "" {
		for _, c := range list {
			if normalize(c.Album) == want {
				return c
			}
		}
	}
	best := list[0]
	for _, c := range list[1:] {
		if c.TrackID < best.TrackID {
			best = c
		}
	}
	return best
}

func pairKey(title, artist string) string { return title + "\x00" + artist }

// normalize folds an artist credit for comparison: case, full-width forms,
// typographic quotes and dashes. Script is preserved; transliterating CJK would
// merge unrelated artists, and the library and the export normally agree on how
// a name is written.
func normalize(s string) string {
	return keyOf(fold(s))
}

// titleKey normalizes a title and drops performer credits, which name who sings
// on a recording rather than which recording it is.
func titleKey(s string) string {
	return keyOf(stripFeatureGroups(fold(s)))
}

func fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E: // full-width ASCII
			r -= 0xFEE0
		case r == '\u00a0' || r == '\u3000':
			r = ' '
		case r == '\u2018' || r == '\u2019' || r == '\u02bc' || r == '\u2032':
			r = '\''
		case r == '\u201c' || r == '\u201d':
			r = '"'
		case (r >= '\u2010' && r <= '\u2015') || r == '\u2212':
			r = '-'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// keyOf keeps letters and digits in any script and collapses everything else to
// single spaces, so punctuation differences do not hide a match.
func keyOf(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// stripFeatureGroups removes "(feat. …)"-style credit groups and a bare
// "feat. …" tail. Brackets that say something else ("(Live)", "(Remastered)",
// "(Instrumental)") are kept: those name a different recording.
func stripFeatureGroups(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		closer, isOpen := bracketCloser(r)
		if !isOpen {
			b.WriteString(s[i : i+size])
			i += size
			continue
		}
		rest := s[i+size:]
		end := strings.IndexRune(rest, closer)
		if end < 0 {
			b.WriteString(s[i : i+size])
			i += size
			continue
		}
		group := rest[:end]
		_, closeSize := utf8.DecodeRuneInString(rest[end:])
		next := i + size + end + closeSize
		if isFeatureCredit(group) {
			i = next
			continue
		}
		b.WriteString(s[i:next])
		i = next
	}
	return cutFeatureTail(b.String())
}

func bracketCloser(r rune) (rune, bool) {
	switch r {
	case '(':
		return ')', true
	case '[':
		return ']', true
	case '{':
		return '}', true
	}
	return 0, false
}

func isFeatureCredit(group string) bool {
	g := strings.TrimSpace(group)
	for _, prefix := range []string{"feat.", "feat ", "ft.", "ft ", "featuring"} {
		if strings.HasPrefix(g, prefix) {
			return true
		}
	}
	return false
}

// cutFeatureTail removes a bare performer credit: "Song feat. X" -> "Song".
func cutFeatureTail(s string) string {
	for _, marker := range []string{" feat. ", " ft. ", " featuring "} {
		if i := strings.Index(s, marker); i >= 0 {
			s = s[:i]
		}
	}
	return s
}

// artistAliases lists the credits an artist name can appear under: the whole
// string and each participant. Library tags keep collaborator credits
// ("Pentakill feat. Jorn Lande", "Masiwei; Asen"), while an export usually
// credits only the primary artist, so the participants are what make those
// rows resolve.
func artistAliases(s string) []string {
	folded := stripFeatureGroups(fold(s))
	out := make([]string, 0, 4)
	seen := make(map[string]bool)
	add := func(raw string) {
		k := keyOf(raw)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, k)
	}
	add(folded)
	add(strings.TrimPrefix(folded, "the "))
	for _, part := range splitCredits(folded) {
		if len([]rune(part)) < 2 {
			continue
		}
		add(part)
	}
	return out
}

// splitCredits separates a multi-artist credit. Only ";" and the spaced forms
// of "&", "/" and "•" count, so "K/DA" and "AC/DC" stay whole. A name built from
// those characters ("Earth, Wind & Fire") is over-split, but the full credit is
// always kept as an alias too, so it still matches as a whole.
func splitCredits(s string) []string {
	s = strings.NewReplacer(
		";", ",",
		" & ", ",",
		" / ", ",",
		" • ", ",", // bullet: how some taggers join a credit list
	).Replace(s)
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
