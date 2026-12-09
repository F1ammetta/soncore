package history

import "testing"

func library() []Candidate {
	return []Candidate{
		{TrackID: "t01", Title: "MOON", Artist: "(G)I‐DLE", Album: "I burn"},
		{TrackID: "t02", Title: "Head Honcho", Artist: "Eminem feat. Ez Mil", Album: "The Death of Slim Shady"},
		{TrackID: "t03", Title: "Gathering Storm", Artist: "Pentakill feat. Jorn Lande, Noora Louhimo & Jose Aranda", Album: "III: Lost Chapter"},
		{TrackID: "t04", Title: "Supernatural", Artist: "ITZY", Album: "GOLD"},
		{TrackID: "t05", Title: "Supernatural", Artist: "NewJeans", Album: "Get Up"},
		{TrackID: "t06", Title: "WDA (Whole Different Animal)", Artist: "aespa", Album: "Whiplash"},
		{TrackID: "t07", Title: "Usseewa", Artist: "Ado", Album: "Kyougen"},
		{TrackID: "t08", Title: "Usseewa", Artist: "Ado", Album: "Usseewa (Single)"},
		{TrackID: "t09", Title: "Tanz mit mir", Artist: "Faun; Santiano", Album: "Midgard"},
	}
}

func TestMatcher(t *testing.T) {
	m := NewMatcher(library())
	cases := []struct {
		name string
		play Play
		want string
		conf Confidence
	}{
		{
			name: "exact artist and title",
			play: Play{Artist: "Ado", Title: "Usseewa"},
			want: "t07", conf: ExactMatch,
		},
		{
			name: "typographic hyphen folds",
			play: Play{Artist: "(G)I-DLE", Title: "MOON"},
			want: "t01", conf: ExactMatch,
		},
		{
			name: "case and punctuation fold",
			play: Play{Artist: "(g)i-dle", Title: "moon"},
			want: "t01", conf: ExactMatch,
		},
		{
			name: "export credits only the featured track's lead",
			play: Play{Artist: "Eminem", Title: "Head Honcho"},
			want: "t02", conf: AliasMatch,
		},
		{
			name: "collaborator list is split",
			play: Play{Artist: "Pentakill", Title: "Gathering Storm"},
			want: "t03", conf: AliasMatch,
		},
		{
			name: "semicolon credit",
			play: Play{Artist: "Santiano", Title: "Tanz mit mir"},
			want: "t09", conf: AliasMatch,
		},
		{
			name: "featured credit inside the title is dropped",
			play: Play{Artist: "aespa", Title: "WDA (Whole Different Animal) (feat. G-Dragon)"},
			want: "t06", conf: ExactMatch,
		},
		{
			name: "album settles duplicate editions",
			play: Play{Artist: "Ado", Title: "Usseewa", Album: "Usseewa (Single)"},
			want: "t08", conf: ExactMatch,
		},
		{
			name: "the right artist wins a repeated title",
			play: Play{Artist: "NewJeans", Title: "Supernatural"},
			want: "t05", conf: ExactMatch,
		},
		{
			// The library has a "Supernatural", but not by this artist. Guessing
			// would teach the recommenders a song the listener never played.
			name: "same title, different artist is not a match",
			play: Play{Artist: "LE SSERAFIM", Title: "Supernatural"},
			want: "", conf: NoMatch,
		},
		{
			name: "different recording stays out",
			play: Play{Artist: "Ado", Title: "Usseewa (Live)"},
			want: "", conf: NoMatch,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, conf := m.Match(tc.play)
			if got.TrackID != tc.want || conf != tc.conf {
				t.Errorf("Match(%q — %q) = %q/%v, want %q/%v",
					tc.play.Artist, tc.play.Title, got.TrackID, conf, tc.want, tc.conf)
			}
		})
	}
}

func TestMatcherTitleMatches(t *testing.T) {
	m := NewMatcher(library())
	if !m.TitleMatches("supernatural") {
		t.Error("TitleMatches(supernatural) = false, want true")
	}
	if m.TitleMatches("Nothing Else Matters") {
		t.Error("TitleMatches(unseen) = true, want false")
	}
}

func TestArtistAliases(t *testing.T) {
	got := artistAliases("Pentakill feat. Jorn Lande, Noora Louhimo & Jose Aranda")
	if len(got) != 1 || got[0] != "pentakill" {
		t.Errorf("aliases = %v, want [pentakill]: the credit tail names performers, "+
			"and the export credits the lead", got)
	}

	if aliases := artistAliases("K/DA"); len(aliases) != 1 {
		t.Errorf("K/DA aliases = %v, want the whole name only", aliases)
	}

	// A bullet-separated credit list ("Nightcord at 25:00 • Kanade Yoisaki") is
	// two performers, and the library may tag only the group.
	if got := artistAliases("Nightcord at 25:00 • Kanade Yoisaki"); len(got) != 3 ||
		got[0] != "nightcord at 25 00 kanade yoisaki" || got[1] != "nightcord at 25 00" {
		t.Errorf("aliases = %v", got)
	}

	aliases := artistAliases("Masiwei; Asen")
	want := []string{"masiwei asen", "masiwei", "asen"}
	if len(aliases) != len(want) {
		t.Fatalf("aliases = %v, want %v", aliases, want)
	}
	for i := range want {
		if aliases[i] != want[i] {
			t.Fatalf("aliases = %v, want %v", aliases, want)
		}
	}
}
