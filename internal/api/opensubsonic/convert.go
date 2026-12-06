package opensubsonic

import (
	"path/filepath"
	"strings"

	"soncore/internal/db"
)

// contentTypes maps a file suffix to a streaming MIME type.
var contentTypes = map[string]string{
	".flac": "audio/flac",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".opus": "audio/ogg",
	".wav":  "audio/wav",
	".wv":   "audio/x-wavpack",
	".ape":  "audio/x-ape",
	".aiff": "audio/aiff",
	".aif":  "audio/aiff",
}

// contentTypeFor returns the MIME type for a path, defaulting to octet-stream.
func contentTypeFor(path string) string {
	if ct, ok := contentTypes[strings.ToLower(filepath.Ext(path))]; ok {
		return ct
	}
	return "application/octet-stream"
}

// suffixFor returns the lowercase extension without the dot.
func suffixFor(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// toArtist converts a db artist into the wire type.
func toArtist(a db.Artist) ArtistID3 {
	return ArtistID3{
		ID:         a.ID,
		Name:       a.Name,
		AlbumCount: a.AlbumCount,
		CoverArt:   coverArtID(a.CoverArt, a.ID),
		Starred:    ISOPtr(a.StarredAt),
	}
}

// toAlbum converts a db album into the wire type.
func toAlbum(a db.Album) AlbumID3 {
	return AlbumID3{
		ID:        a.ID,
		Name:      a.Name,
		Artist:    a.ArtistName,
		ArtistID:  a.ArtistID,
		CoverArt:  coverArtID(a.CoverArt, a.ID),
		SongCount: a.SongCount,
		Duration:  int(a.DurationMS / 1000),
		PlayCount: a.PlayCount,
		Created:   ISO(a.CreatedAt),
		Starred:   ISOPtr(a.StarredAt),
		Year:      a.Year,
		Genre:     a.Genre,
		IsDir:     true,
		Parent:    a.ArtistID,
		Title:     a.Name,
		Album:     a.ArtistName,
		Song:      []Child{},
		Artists:   SimpleArtists{{ID: a.ArtistID, Name: a.ArtistName}},
	}
}

// toChild converts a db track into the wire type.
func toChild(t db.Track) Child {
	c := Child{
		ID:            t.ID,
		Parent:        t.AlbumID,
		IsDir:         false,
		Title:         t.Title,
		Album:         t.AlbumName,
		Artist:        t.ArtistName,
		Track:         t.TrackNumber,
		Year:          t.Year,
		Genre:         t.Genre,
		CoverArt:      coverArtID("", t.AlbumID),
		Size:          t.FileSize,
		ContentType:   contentTypeFor(t.FilePath),
		Suffix:        suffixFor(t.FilePath),
		Duration:      int(t.DurationMS / 1000),
		BitRate:       t.Bitrate,
		Path:          t.FilePath,
		DiscNumber:    t.DiscNumber,
		Created:       ISO(t.CreatedAt),
		AlbumID:       t.AlbumID,
		ArtistID:      t.ArtistID,
		Type:          "music",
		Starred:       ISOPtr(t.StarredAt),
		UserRating:    t.Rating,
		PlayCount:     t.PlayCount,
		SortName:      t.SortTitle,
		MediaType:     "song",
		ChannelCount:  t.Channels,
		SamplingRate:  t.SampleRate,
		BitDepth:      t.BitDepth,
		DisplayArtist: t.ArtistName,
		Artists:       SimpleArtists{{ID: t.ArtistID, Name: t.ArtistName}},
		AlbumArtists:  SimpleArtists{{ID: albumArtistID(t), Name: albumArtistName(t)}},
	}
	if c.DiscNumber == 0 {
		c.DiscNumber = 1
	}
	if t.ReplayGainDB != nil {
		c.ReplayGain = &ReplayGain{TrackGain: *t.ReplayGainDB}
	}
	return c
}

// albumArtistID/Name fall back to the track artist for libraries that predate
// the album_artist_id column or files with no album-artist tag.
func albumArtistID(t db.Track) string {
	if t.AlbumArtistID != "" {
		return t.AlbumArtistID
	}
	return t.ArtistID
}

func albumArtistName(t db.Track) string {
	if t.AlbumArtistName != "" {
		return t.AlbumArtistName
	}
	return t.ArtistName
}

// coverArtID returns the id clients should request. An explicit cached cover
// wins; otherwise the album id is used, which is what the cover handler keys on.
func coverArtID(explicit, fallback string) string {
	if explicit != "" {
		return explicit
	}
	return fallback
}

// groupIndexes buckets artists by their first letter, honouring the
// "ignoredArticles" convention (The Beatles -> B).
func groupIndexes(artists []db.Artist, ignoredArticles string) []Index {
	ignored := strings.Fields(ignoredArticles)
	byLetter := map[string][]ArtistID3{}
	var order []string

	for _, a := range artists {
		letter := initial(a.SortNameOrName(ignored))
		if _, seen := byLetter[letter]; !seen {
			order = append(order, letter)
		}
		byLetter[letter] = append(byLetter[letter], toArtist(a))
	}

	// "#" sorts last, everything else alphabetically.
	sortLetters(order)

	out := make([]Index, 0, len(order))
	for _, l := range order {
		out = append(out, Index{Name: l, Artist: byLetter[l]})
	}
	return out
}

func initial(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "#"
	}
	r := []rune(strings.ToUpper(name))[0]
	if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
		return string(r)
	}
	return "#"
}

func sortLetters(letters []string) {
	// Tiny insertion sort: the list is at most ~37 entries.
	for i := 1; i < len(letters); i++ {
		for j := i; j > 0; j-- {
			if lessLetter(letters[j], letters[j-1]) {
				letters[j], letters[j-1] = letters[j-1], letters[j]
			} else {
				break
			}
		}
	}
}

func lessLetter(a, b string) bool {
	if a == "#" {
		return false
	}
	if b == "#" {
		return true
	}
	return a < b
}

// emptyIndexes keeps the JSON array present when a library has no artists: a
// nil slice marshals as null, which clients that expect an array reject.
func emptyIndexes(indexes []Index) []Index {
	if indexes == nil {
		return []Index{}
	}
	return indexes
}
