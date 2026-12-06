package db

import "strings"

// Artist is the canonical artist row plus derived counts used by the API.
type Artist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SortName   string `json:"sortName,omitempty"`
	AlbumCount int    `json:"albumCount"`
	CoverArt   string `json:"coverArt,omitempty"`
	StarredAt  *int64 `json:"starredAt,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}

// Album is the canonical album row plus derived counts.
type Album struct {
	ID         string `json:"id"`
	ArtistID   string `json:"artistId,omitempty"`
	ArtistName string `json:"artist,omitempty"`
	Name       string `json:"name"`
	SortName   string `json:"sortName,omitempty"`
	Year       int    `json:"year,omitempty"`
	Genre      string `json:"genre,omitempty"`
	CoverArt   string `json:"coverArt,omitempty"`
	SongCount  int    `json:"songCount"`
	DurationMS int64  `json:"durationMs"`
	PlayCount  int64  `json:"playCount"`
	StarredAt  *int64 `json:"starredAt,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}

// Track is a song row joined with album/artist display names.
type Track struct {
	ID         string `json:"id"`
	AlbumID    string `json:"albumId,omitempty"`
	AlbumName  string `json:"album,omitempty"`
	ArtistID   string `json:"artistId,omitempty"`
	ArtistName string `json:"artist,omitempty"`
	// AlbumArtistID/Name are the release-level artist, which differs from the
	// track artist on compilations and "feat." tracks.
	AlbumArtistID   string   `json:"albumArtistId,omitempty"`
	AlbumArtistName string   `json:"albumArtist,omitempty"`
	Title           string   `json:"title"`
	SortTitle       string   `json:"sortTitle,omitempty"`
	TrackNumber     int      `json:"trackNumber"`
	DiscNumber      int      `json:"discNumber"`
	Year            int      `json:"year,omitempty"`
	Genre           string   `json:"genre,omitempty"`
	DurationMS      int64    `json:"durationMs"`
	Bitrate         int      `json:"bitrate"`
	SampleRate      int      `json:"sampleRate"`
	Channels        int      `json:"channels"`
	BitDepth        int      `json:"bitDepth,omitempty"`
	Format          string   `json:"format,omitempty"`
	FilePath        string   `json:"filePath"`
	FileMTime       int64    `json:"fileMtime"`
	FileSize        int64    `json:"fileSize"`
	ReplayGainDB    *float64 `json:"replayGainDb,omitempty"`
	PlayCount       int64    `json:"playCount"`
	SkipCount       int64    `json:"skipCount"`
	LastPlayedAt    *int64   `json:"lastPlayedAt,omitempty"`
	Rating          int      `json:"rating"`
	StarredAt       *int64   `json:"starredAt,omitempty"`
	CreatedAt       int64    `json:"createdAt"`
	UpdatedAt       int64    `json:"updatedAt"`
}

// User is the auth-relevant projection of the users table.
type User struct {
	ID           string
	Username     string
	PasswordEnc  []byte
	PasswordHash string
	IsAdmin      bool
	Enabled      bool
	// SessionVersion invalidates outstanding JWTs when credentials change.
	SessionVersion int64
	CreatedAt      int64
}

// Genre is an aggregate row for getGenres.
type Genre struct {
	Name       string
	SongCount  int
	AlbumCount int
}

// SortNameOrName returns the sort name, falling back to the display name and
// stripping a leading ignored article ("The Beatles" -> "Beatles").
func (a Artist) SortNameOrName(ignored []string) string {
	name := a.SortName
	if name == "" {
		name = a.Name
	}
	lower := strings.ToLower(name)
	for _, article := range ignored {
		prefix := strings.ToLower(article) + " "
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(name[len(prefix):])
		}
	}
	return name
}

// ScanStatus mirrors the scan_state row.
type ScanStatus struct {
	Scanning  bool
	Count     int64
	LastScan  *int64
	StartedAt *int64
	Current   string
	Error     string
}
