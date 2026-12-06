// Package opensubsonic implements the OpenSubsonic wire format.
//
// Every struct here carries both JSON and XML tags. JSON keys follow the
// OpenSubsonic JSON spec (camelCase, `"subsonic-response"` wrapper) while XML
// follows the legacy Subsonic schema (scalars as attributes, RFC3339 dates).
package opensubsonic

import (
	"encoding/xml"
	"strconv"
	"time"
)

// Envelope is the outer `subsonic-response` object. Exactly one payload field
// is populated per request; everything else is omitted.
type Envelope struct {
	XMLName xml.Name `json:"-" xml:"subsonic-response"`
	Xmlns   string   `json:"-" xml:"xmlns,attr"`

	Status        string `json:"status" xml:"status,attr"`
	Version       string `json:"version" xml:"version,attr"`
	Type          string `json:"type,omitempty" xml:"type,attr,omitempty"`
	ServerVersion string `json:"serverVersion,omitempty" xml:"serverVersion,attr,omitempty"`
	OpenSubsonic  bool   `json:"openSubsonic,omitempty" xml:"openSubsonic,attr,omitempty"`

	Error *Error `json:"error,omitempty" xml:"error,omitempty"`

	License           *License           `json:"license,omitempty" xml:"license,omitempty"`
	TokenInfo         *TokenInfo         `json:"tokenInfo,omitempty" xml:"tokenInfo,omitempty"`
	MusicFolders      *MusicFolders      `json:"musicFolders,omitempty" xml:"musicFolders,omitempty"`
	Indexes           *Indexes           `json:"indexes,omitempty" xml:"indexes,omitempty"`
	Artists           *Artists           `json:"artists,omitempty" xml:"artists,omitempty"`
	Artist            *ArtistID3         `json:"artist,omitempty" xml:"artist,omitempty"`
	Album             *AlbumWithSongs    `json:"album,omitempty" xml:"album,omitempty"`
	Song              *Child             `json:"song,omitempty" xml:"song,omitempty"`
	Directory         *Directory         `json:"directory,omitempty" xml:"directory,omitempty"`
	Genres            *Genres            `json:"genres,omitempty" xml:"genres,omitempty"`
	AlbumList         *AlbumList         `json:"albumList,omitempty" xml:"albumList,omitempty"`
	AlbumList2        *AlbumList         `json:"albumList2,omitempty" xml:"albumList2,omitempty"`
	SearchResult2     *SearchResult      `json:"searchResult2,omitempty" xml:"searchResult2,omitempty"`
	SearchResult3     *SearchResult      `json:"searchResult3,omitempty" xml:"searchResult3,omitempty"`
	Starred           *Starred           `json:"starred,omitempty" xml:"starred,omitempty"`
	Starred2          *Starred           `json:"starred2,omitempty" xml:"starred2,omitempty"`
	RandomSongs       *Songs             `json:"randomSongs,omitempty" xml:"randomSongs,omitempty"`
	SongsByGenre      *Songs             `json:"songsByGenre,omitempty" xml:"songsByGenre,omitempty"`
	TopSongs          *Songs             `json:"topSongs,omitempty" xml:"topSongs,omitempty"`
	SimilarSongs      *Songs             `json:"similarSongs,omitempty" xml:"similarSongs,omitempty"`
	SimilarSongs2     *Songs             `json:"similarSongs2,omitempty" xml:"similarSongs2,omitempty"`
	SonicMatch        []SonicMatch       `json:"sonicMatch,omitempty" xml:"sonicMatch,omitempty"`
	ScanStatus        *ScanStatus        `json:"scanStatus,omitempty" xml:"scanStatus,omitempty"`
	NowPlaying        *NowPlaying        `json:"nowPlaying,omitempty" xml:"nowPlaying,omitempty"`
	PlayQueue         *PlayQueue         `json:"playQueue,omitempty" xml:"playQueue,omitempty"`
	Playlists         *Playlists         `json:"playlists,omitempty" xml:"playlists,omitempty"`
	Playlist          *Playlist          `json:"playlist,omitempty" xml:"playlist,omitempty"`
	Lyrics            *Lyrics            `json:"lyrics,omitempty" xml:"lyrics,omitempty"`
	LyricsList        *LyricsList        `json:"lyricsList,omitempty" xml:"lyricsList,omitempty"`
	TranscodeDecision *TranscodeDecision `json:"transcodeDecision,omitempty" xml:"transcodeDecision,omitempty"`
	User              *UserInfo          `json:"user,omitempty" xml:"user,omitempty"`
	Users             *Users             `json:"users,omitempty" xml:"users,omitempty"`
	// ArtistInfo/AlbumInfo carry the v1 payloads, ArtistInfo2/AlbumInfo2 the
	// v2 ones; the children are identical.
	ArtistInfo   *ArtistInfo   `json:"artistInfo,omitempty" xml:"artistInfo,omitempty"`
	ArtistInfo2  *ArtistInfo   `json:"artistInfo2,omitempty" xml:"artistInfo2,omitempty"`
	AlbumInfo    *AlbumInfo    `json:"albumInfo,omitempty" xml:"albumInfo,omitempty"`
	AlbumInfo2   *AlbumInfo    `json:"albumInfo2,omitempty" xml:"albumInfo2,omitempty"`
	SearchResult *SearchResult `json:"searchResult,omitempty" xml:"searchResult,omitempty"`
	Bookmarks    *Bookmarks    `json:"bookmarks,omitempty" xml:"bookmarks,omitempty"`

	JukeboxStatus         *JukeboxStatus         `json:"jukeboxStatus,omitempty" xml:"jukeboxStatus,omitempty"`
	InternetRadioStations *InternetRadioStations `json:"internetRadioStations,omitempty" xml:"internetRadioStations,omitempty"`
	Shares                *Shares                `json:"shares,omitempty" xml:"shares,omitempty"`
	Podcasts              *Podcasts              `json:"podcasts,omitempty" xml:"podcasts,omitempty"`
	NewestPodcasts        *NewestPodcasts        `json:"newestPodcasts,omitempty" xml:"newestPodcasts,omitempty"`
	Videos                *Videos                `json:"videos,omitempty" xml:"videos,omitempty"`
	ChatMessages          *ChatMessages          `json:"chatMessages,omitempty" xml:"chatMessages,omitempty"`

	OpenSubsonicExtensions ExtensionList `json:"openSubsonicExtensions,omitempty" xml:"openSubsonicExtensions,omitempty"`
}

// Error is the Subsonic error object.
type Error struct {
	Code    int    `json:"code" xml:"code,attr"`
	Message string `json:"message" xml:"message,attr"`
}

// License is always valid for a self-hosted server.
type License struct {
	Valid          bool   `json:"valid" xml:"valid,attr"`
	Email          string `json:"email,omitempty" xml:"email,attr,omitempty"`
	LicenseExpires string `json:"licenseExpires,omitempty" xml:"licenseExpires,attr,omitempty"`
}

// TokenInfo echoes the authenticated account.
type TokenInfo struct {
	Username string `json:"username" xml:"username,attr"`
	Admin    bool   `json:"admin,omitempty" xml:"admin,attr,omitempty"`
}

// UserInfo is the getUser/getUsers payload. Roles mirror what this server
// actually permits; unused capabilities are false.
type UserInfo struct {
	Username            string `json:"username" xml:"username,attr"`
	Email               string `json:"email,omitempty" xml:"email,attr,omitempty"`
	ScrobblingEnabled   bool   `json:"scrobblingEnabled" xml:"scrobblingEnabled,attr"`
	AdminRole           bool   `json:"adminRole" xml:"adminRole,attr"`
	SettingsRole        bool   `json:"settingsRole" xml:"settingsRole,attr"`
	DownloadRole        bool   `json:"downloadRole" xml:"downloadRole,attr"`
	UploadRole          bool   `json:"uploadRole" xml:"uploadRole,attr"`
	PlaylistRole        bool   `json:"playlistRole" xml:"playlistRole,attr"`
	CoverArtRole        bool   `json:"coverArtRole" xml:"coverArtRole,attr"`
	CommentRole         bool   `json:"commentRole" xml:"commentRole,attr"`
	PodcastRole         bool   `json:"podcastRole" xml:"podcastRole,attr"`
	ShareRole           bool   `json:"shareRole" xml:"shareRole,attr"`
	VideoConversionRole bool   `json:"videoConversionRole" xml:"videoConversionRole,attr"`
	JukeboxRole         bool   `json:"jukeboxRole" xml:"jukeboxRole,attr"`
	StreamRole          bool   `json:"streamRole" xml:"streamRole,attr"`
	Folder              []int  `json:"folder,omitempty" xml:"folder,omitempty"`
}

// Users wraps getUser results for getUsers.
type Users struct {
	Users []UserInfo `json:"user" xml:"user"`
}

// Extension advertises an OpenSubsonic extension.
type Extension struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// ExtensionList serializes as a JSON array but as the XML wrapper
// <openSubsonicExtensions><openSubsonicExtension .../></openSubsonicExtensions>.
// It is a named slice so the wrapper is omitted entirely when empty.
type ExtensionList []Extension

// MarshalXML renders the wrapper plus one element per extension.
func (l ExtensionList) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	if len(l) == 0 {
		return nil
	}
	start.Name.Local = "openSubsonicExtensions"
	start.Attr = nil
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	for _, e := range l {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	return enc.EncodeToken(start.End())
}

// MarshalXML renders versions as a comma-separated attribute, matching the
// OpenSubsonic XML examples.
func (e Extension) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	start.Name.Local = "openSubsonicExtension"
	start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "name"}, Value: e.Name})
	v := ""
	for i, n := range e.Versions {
		if i > 0 {
			v += ","
		}
		v += strconv.Itoa(n)
	}
	start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "versions"}, Value: v})
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	return enc.EncodeToken(start.End())
}

// MusicFolders wraps getMusicFolders.
type MusicFolders struct {
	Folders []MusicFolder `json:"musicFolder" xml:"musicFolder"`
}

// MusicFolder is a library root.
type MusicFolder struct {
	ID   int    `json:"id" xml:"id,attr"`
	Name string `json:"name,omitempty" xml:"name,attr,omitempty"`
}

// Indexes is the getIndexes payload.
type Indexes struct {
	IgnoredArticles string     `json:"ignoredArticles" xml:"ignoredArticles,attr"`
	LastModified    int64      `json:"lastModified" xml:"lastModified,attr"`
	Index           []Index    `json:"index" xml:"index"`
	Child           []Child    `json:"child" xml:"child"`
	Shortcut        []Shortcut `json:"shortcut" xml:"shortcut"`
}

// Shortcut is a getIndexes quick-jump entry; Soncore has no shortcuts.
type Shortcut struct {
	ID   string `json:"id" xml:"id,attr"`
	Name string `json:"name" xml:"name,attr"`
}

// Index is a letter bucket of artists.
type Index struct {
	Name   string      `json:"name" xml:"name,attr"`
	Artist []ArtistID3 `json:"artist,omitempty" xml:"artist,omitempty"`
}

// Artists is the getArtists payload.
type Artists struct {
	IgnoredArticles string  `json:"ignoredArticles" xml:"ignoredArticles,attr"`
	Index           []Index `json:"index" xml:"index"`
}

// SimpleArtist is the id/name pair OpenSubsonic embeds in song and album
// payloads. Clients use it to show several artists without another request.
type SimpleArtist struct {
	ID   string `json:"id" xml:"id,attr"`
	Name string `json:"name" xml:"name,attr"`
}

// SimpleArtists marshals as a JSON array and as <artists><artist .../></artists>
// in XML, which is the shape the OpenSubsonic spec documents.
type SimpleArtists []SimpleArtist

// MarshalXML wraps the entries in the field's element name.
func (l SimpleArtists) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	if len(l) == 0 {
		return nil
	}
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	for _, a := range l {
		child := xml.StartElement{Name: xml.Name{Local: "artist"}, Attr: []xml.Attr{
			{Name: xml.Name{Local: "id"}, Value: a.ID},
			{Name: xml.Name{Local: "name"}, Value: a.Name},
		}}
		if err := enc.EncodeToken(child); err != nil {
			return err
		}
		if err := enc.EncodeToken(child.End()); err != nil {
			return err
		}
	}
	return enc.EncodeToken(start.End())
}

// ArtistID3 is the modern artist representation.
type ArtistID3 struct {
	ID             string     `json:"id" xml:"id,attr"`
	Name           string     `json:"name" xml:"name,attr"`
	AlbumCount     int        `json:"albumCount" xml:"albumCount,attr"`
	CoverArt       string     `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	Starred        string     `json:"starred,omitempty" xml:"starred,attr,omitempty"`
	ArtistImageURL string     `json:"artistImageUrl,omitempty" xml:"artistImageUrl,attr,omitempty"`
	Album          []AlbumID3 `json:"album,omitempty" xml:"album,omitempty"`
}

// AlbumID3 is the modern album representation.
type AlbumID3 struct {
	ID        string `json:"id" xml:"id,attr"`
	Name      string `json:"name" xml:"name,attr"`
	Artist    string `json:"artist,omitempty" xml:"artist,attr,omitempty"`
	ArtistID  string `json:"artistId,omitempty" xml:"artistId,attr,omitempty"`
	CoverArt  string `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	SongCount int    `json:"songCount" xml:"songCount,attr"`
	Duration  int    `json:"duration" xml:"duration,attr"`
	PlayCount int64  `json:"playCount,omitempty" xml:"playCount,attr,omitempty"`
	Created   string `json:"created" xml:"created,attr"`
	Starred   string `json:"starred,omitempty" xml:"starred,attr,omitempty"`
	Year      int    `json:"year,omitempty" xml:"year,attr,omitempty"`
	Genre     string `json:"genre,omitempty" xml:"genre,attr,omitempty"`
	// Title and Album repeat Name and Artist: the spec names these fields
	// name/artist, but some clients also read title/album on album payloads.
	Title   string        `json:"title,omitempty" xml:"title,attr,omitempty"`
	Album   string        `json:"album,omitempty" xml:"album,attr,omitempty"`
	Song    []Child       `json:"song" xml:"song"`
	IsDir   bool          `json:"isDir,omitempty" xml:"isDir,attr,omitempty"`
	IsVideo bool          `json:"isVideo" xml:"isVideo,attr"`
	Parent  string        `json:"parent,omitempty" xml:"parent,attr,omitempty"`
	Artists SimpleArtists `json:"artists,omitempty" xml:"artists,omitempty"`
}

// AlbumWithSongs adds the track list for getAlbum.
type AlbumWithSongs struct {
	AlbumID3
	Songs []Child `json:"song" xml:"song"`
}

// Child is a song / directory child.
type Child struct {
	ID             string        `json:"id" xml:"id,attr"`
	Parent         string        `json:"parent,omitempty" xml:"parent,attr,omitempty"`
	IsDir          bool          `json:"isDir" xml:"isDir,attr"`
	Title          string        `json:"title" xml:"title,attr"`
	Album          string        `json:"album,omitempty" xml:"album,attr,omitempty"`
	Artist         string        `json:"artist,omitempty" xml:"artist,attr,omitempty"`
	Track          int           `json:"track,omitempty" xml:"track,attr,omitempty"`
	Year           int           `json:"year,omitempty" xml:"year,attr,omitempty"`
	Genre          string        `json:"genre,omitempty" xml:"genre,attr,omitempty"`
	CoverArt       string        `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	Size           int64         `json:"size,omitempty" xml:"size,attr,omitempty"`
	ContentType    string        `json:"contentType,omitempty" xml:"contentType,attr,omitempty"`
	Suffix         string        `json:"suffix,omitempty" xml:"suffix,attr,omitempty"`
	Duration       int           `json:"duration,omitempty" xml:"duration,attr,omitempty"`
	BitRate        int           `json:"bitRate,omitempty" xml:"bitRate,attr,omitempty"`
	Path           string        `json:"path,omitempty" xml:"path,attr,omitempty"`
	DiscNumber     int           `json:"discNumber,omitempty" xml:"discNumber,attr,omitempty"`
	Created        string        `json:"created,omitempty" xml:"created,attr,omitempty"`
	AlbumID        string        `json:"albumId,omitempty" xml:"albumId,attr,omitempty"`
	ArtistID       string        `json:"artistId,omitempty" xml:"artistId,attr,omitempty"`
	Type           string        `json:"type,omitempty" xml:"type,attr,omitempty"`
	Starred        string        `json:"starred,omitempty" xml:"starred,attr,omitempty"`
	UserRating     int           `json:"userRating,omitempty" xml:"userRating,attr,omitempty"`
	PlayCount      int64         `json:"playCount,omitempty" xml:"playCount,attr,omitempty"`
	DiscTitle      string        `json:"discTitle,omitempty" xml:"discTitle,attr,omitempty"`
	Comment        string        `json:"comment,omitempty" xml:"comment,attr,omitempty"`
	SortName       string        `json:"sortName,omitempty" xml:"sortName,attr,omitempty"`
	MediaType      string        `json:"mediaType,omitempty" xml:"mediaType,attr,omitempty"`
	BPM            int           `json:"bpm,omitempty" xml:"bpm,attr,omitempty"`
	ChannelCount   int           `json:"channelCount,omitempty" xml:"channelCount,attr,omitempty"`
	SamplingRate   int           `json:"samplingRate,omitempty" xml:"samplingRate,attr,omitempty"`
	BitDepth       int           `json:"bitDepth,omitempty" xml:"bitDepth,attr,omitempty"`
	Mood           string        `json:"mood,omitempty" xml:"mood,attr,omitempty"`
	ReplayGain     *ReplayGain   `json:"replayGain,omitempty" xml:"replayGain,omitempty"`
	DisplayArtist  string        `json:"displayArtist,omitempty" xml:"displayArtist,attr,omitempty"`
	ExplicitStatus string        `json:"explicitStatus,omitempty" xml:"explicitStatus,attr,omitempty"`
	Artists        SimpleArtists `json:"artists,omitempty" xml:"artists,omitempty"`
	AlbumArtists   SimpleArtists `json:"albumArtists,omitempty" xml:"albumArtists,omitempty"`
	// IsVideo is part of the spec's song payload; the scanner indexes audio.
	IsVideo bool `json:"isVideo" xml:"isVideo,attr"`
}

// ReplayGain carries track gain/peak values.
type ReplayGain struct {
	TrackGain    float64 `json:"trackGain,omitempty" xml:"trackGain,attr,omitempty"`
	AlbumGain    float64 `json:"albumGain,omitempty" xml:"albumGain,attr,omitempty"`
	TrackPeak    float64 `json:"trackPeak,omitempty" xml:"trackPeak,attr,omitempty"`
	AlbumPeak    float64 `json:"albumPeak,omitempty" xml:"albumPeak,attr,omitempty"`
	BaseGain     float64 `json:"baseGain,omitempty" xml:"baseGain,attr,omitempty"`
	FallbackGain float64 `json:"fallbackGain,omitempty" xml:"fallbackGain,attr,omitempty"`
}

// Directory is the getMusicDirectory payload.
type Directory struct {
	ID       string  `json:"id" xml:"id,attr"`
	Parent   string  `json:"parent,omitempty" xml:"parent,attr,omitempty"`
	Name     string  `json:"name" xml:"name,attr"`
	Title    string  `json:"title,omitempty" xml:"title,attr,omitempty"`
	IsDir    bool    `json:"isDir" xml:"isDir,attr"`
	Starred  string  `json:"starred,omitempty" xml:"starred,attr,omitempty"`
	Children []Child `json:"child,omitempty" xml:"child,omitempty"`
}

// Genres wraps getGenres.
type Genres struct {
	Genres []Genre `json:"genre" xml:"genre"`
}

// Genre is a genre aggregate.
type Genre struct {
	Name       string `json:"value" xml:"value,attr"`
	SongCount  int    `json:"songCount" xml:"songCount,attr"`
	AlbumCount int    `json:"albumCount" xml:"albumCount,attr"`
}

// AlbumList wraps getAlbumList / getAlbumList2.
type AlbumList struct {
	Albums []AlbumID3 `json:"album" xml:"album"`
}

// SearchResult wraps search2 / search3.
type SearchResult struct {
	Artists []ArtistID3 `json:"artist,omitempty" xml:"artist,omitempty"`
	Albums  []AlbumID3  `json:"album,omitempty" xml:"album,omitempty"`
	Songs   []Child     `json:"song,omitempty" xml:"song,omitempty"`
}

// Starred wraps getStarred / getStarred2.
type Starred struct {
	Artists []ArtistID3 `json:"artist" xml:"artist"`
	Albums  []AlbumID3  `json:"album" xml:"album"`
	Songs   []Child     `json:"song" xml:"song"`
}

// Songs is a flat song list.
type Songs struct {
	Songs []Child `json:"song" xml:"song"`
}

// SonicMatch is one entry of the OpenSubsonic sonicSimilarity extension:
// a track plus its normalized 0..1 similarity to the reference track.
type SonicMatch struct {
	Entry      Child   `json:"entry" xml:"entry"`
	Similarity float64 `json:"similarity" xml:"similarity"`
}

// ScanStatus is the getScanStatus payload.
type ScanStatus struct {
	FolderCount int    `json:"folderCount" xml:"folderCount,attr"`
	Scanning    bool   `json:"scanning" xml:"scanning,attr"`
	Count       int64  `json:"count" xml:"count,attr"`
	LastScan    string `json:"lastScan,omitempty" xml:"lastScan,attr,omitempty"`
	Current     string `json:"currentScan,omitempty" xml:"currentScan,attr,omitempty"`
	Error       string `json:"error,omitempty" xml:"error,attr,omitempty"`
}

// NowPlaying wraps getNowPlaying.
type NowPlaying struct {
	Entries []NowPlayingEntry `json:"entry,omitempty" xml:"entry,omitempty"`
}

// NowPlayingEntry is a currently playing song.
type NowPlayingEntry struct {
	Child
	Username   string `json:"username" xml:"username,attr"`
	MinutesAgo int    `json:"minutesAgo" xml:"minutesAgo,attr"`
	PlayerName string `json:"playerName,omitempty" xml:"playerName,attr,omitempty"`
}

// PlayQueue is the getPlayQueue payload.
type PlayQueue struct {
	Current string `json:"current,omitempty" xml:"current,attr,omitempty"`
	// CurrentIndex is the indexBasedQueue extension's cursor. It is a pointer
	// so getPlayQueueByIndex can emit 0 (a valid cursor) while the legacy
	// getPlayQueue omits the attribute entirely.
	CurrentIndex *int    `json:"currentIndex,omitempty" xml:"currentIndex,attr,omitempty"`
	Position     int64   `json:"position,omitempty" xml:"position,attr,omitempty"`
	Username     string  `json:"username" xml:"username,attr"`
	Changed      string  `json:"changed" xml:"changed,attr"`
	ChangedBy    string  `json:"changedBy" xml:"changedBy,attr"`
	Entries      []Child `json:"entry" xml:"entry"`
}

// Playlists wraps getPlaylists.
type Playlists struct {
	Playlists []Playlist `json:"playlist" xml:"playlist"`
}

// Playlist is a playlist row.
type Playlist struct {
	ID        string `json:"id" xml:"id,attr"`
	Name      string `json:"name" xml:"name,attr"`
	Comment   string `json:"comment,omitempty" xml:"comment,attr,omitempty"`
	Owner     string `json:"owner,omitempty" xml:"owner,attr,omitempty"`
	SongCount int    `json:"songCount" xml:"songCount,attr"`
	Duration  int    `json:"duration" xml:"duration,attr"`
	Created   string `json:"created" xml:"created,attr"`
	Changed   string `json:"changed" xml:"changed,attr"`
	// CoverArt points at a composed image served by getCoverArt. Without it
	// clients render generated playlists as an empty tile.
	CoverArt string `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	// Readonly is true for server-generated playlists (recommendations and
	// published mixes); clients should hide edit actions.
	Readonly bool `json:"readonly,omitempty" xml:"readonly,attr,omitempty"`
	// ValidUntil tells a client when the contents may have changed.
	ValidUntil string `json:"validUntil,omitempty" xml:"validUntil,attr,omitempty"`
	// Public is required by the OpenSubsonic playlist payload.
	Public bool `json:"public" xml:"public,attr"`

	Entries []Child `json:"entry,omitempty" xml:"entry,omitempty"`
}

// Lyrics is the legacy getLyrics payload.
type Lyrics struct {
	Artist string `json:"artist,omitempty" xml:"artist,attr,omitempty"`
	Title  string `json:"title,omitempty" xml:"title,attr,omitempty"`
	Value  string `json:"value" xml:",chardata"`
}

// LyricsList wraps getLyricsBySongId.
type LyricsList struct {
	StructuredLyrics []StructuredLyrics `json:"structuredLyrics,omitempty" xml:"structuredLyrics,omitempty"`
}

// StructuredLyrics is one synchronized lyrics document.
type StructuredLyrics struct {
	DisplayArtist string `json:"displayArtist,omitempty" xml:"displayArtist,attr,omitempty"`
	DisplayTitle  string `json:"displayTitle,omitempty" xml:"displayTitle,attr,omitempty"`
	Lang          string `json:"lang" xml:"lang,attr"`
	Synced        bool   `json:"synced" xml:"synced,attr"`
	Offset        int64  `json:"offset,omitempty" xml:"offset,attr,omitempty"`
	Lines         []Line `json:"line,omitempty" xml:"line,omitempty"`
}

// Line is a single lyrics line with a millisecond offset.
type Line struct {
	// Start is milliseconds from the beginning; zero is a valid start (the
	// first line of many files), so it must not be omitted.
	Start int64  `json:"start" xml:"start,attr"`
	Value string `json:"value" xml:",chardata"`
}

// TranscodeDecision is the (non-standard, Navidrome-style) payload used by
// clients that probe capabilities before starting a stream.
type TranscodeDecision struct {
	CanDirectPlay   bool             `json:"canDirectPlay" xml:"canDirectPlay,attr"`
	CanTranscode    bool             `json:"canTranscode" xml:"canTranscode,attr"`
	TranscodeReason string           `json:"transcodeReason,omitempty" xml:"transcodeReason,attr,omitempty"`
	TranscodeParams *TranscodeParams `json:"transcodeParams,omitempty" xml:"transcodeParams,omitempty"`
}

// TranscodeParams describes the selected transcode target.
type TranscodeParams struct {
	Format     string `json:"format" xml:"format,attr"`
	MaxBitRate int    `json:"maxBitRate,omitempty" xml:"maxBitRate,attr,omitempty"`
}

// ISO renders a Unix timestamp as RFC3339 (Subsonic's date format).
func ISO(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

// ISOPtr renders an optional timestamp.
func ISOPtr(ts *int64) string {
	if ts == nil {
		return ""
	}
	return ISO(*ts)
}

// ArtistInfo is the getArtistInfo/getArtistInfo2 payload. Text and images come
// from Last.fm when an API key is configured; similar artists are resolved to
// local ones so a client can navigate them.
type ArtistInfo struct {
	Biography      string      `json:"biography,omitempty" xml:"biography,omitempty"`
	MusicBrainzID  string      `json:"musicBrainzId,omitempty" xml:"musicBrainzId,omitempty"`
	LastFmURL      string      `json:"lastFmUrl,omitempty" xml:"lastFmUrl,omitempty"`
	SmallImageURL  string      `json:"smallImageUrl,omitempty" xml:"smallImageUrl,omitempty"`
	MediumImageURL string      `json:"mediumImageUrl,omitempty" xml:"mediumImageUrl,omitempty"`
	LargeImageURL  string      `json:"largeImageUrl,omitempty" xml:"largeImageUrl,omitempty"`
	SimilarArtist  []ArtistID3 `json:"similarArtist,omitempty" xml:"similarArtist,omitempty"`
}

// AlbumInfo is the getAlbumInfo/getAlbumInfo2 payload.
type AlbumInfo struct {
	Notes          string `json:"notes,omitempty" xml:"notes,omitempty"`
	MusicBrainzID  string `json:"musicBrainzId,omitempty" xml:"musicBrainzId,omitempty"`
	LastFmURL      string `json:"lastFmUrl,omitempty" xml:"lastFmUrl,omitempty"`
	SmallImageURL  string `json:"smallImageUrl,omitempty" xml:"smallImageUrl,omitempty"`
	MediumImageURL string `json:"mediumImageUrl,omitempty" xml:"mediumImageUrl,omitempty"`
	LargeImageURL  string `json:"largeImageUrl,omitempty" xml:"largeImageUrl,omitempty"`
}

// Bookmark is one saved playback position.
type Bookmark struct {
	Entry    Child  `json:"entry" xml:"entry"`
	Position int64  `json:"position" xml:"position,attr"`
	Username string `json:"username" xml:"username,attr"`
	Comment  string `json:"comment,omitempty" xml:"comment,attr,omitempty"`
	Created  string `json:"created" xml:"created,attr"`
}

// Bookmarks wraps getBookmarks. Soncore stores no bookmark rows yet, so this is
// an always-empty (but valid) list rather than an unknown-method error.
type Bookmarks struct {
	Items []Bookmark `json:"bookmark" xml:"bookmark"`
}

// JukeboxStatus is the payload of jukeboxControl. Soncore has no server-side
// player, so the status is always idle; the shape lets clients probe support.
type JukeboxStatus struct {
	CurrentIndex int     `json:"currentIndex" xml:"currentIndex,attr"`
	Playing      bool    `json:"playing" xml:"playing,attr"`
	Gain         float64 `json:"gain" xml:"gain,attr"`
	Position     int64   `json:"position,omitempty" xml:"position,attr,omitempty"`
}

// InternetRadioStation is one user-defined stream.
type InternetRadioStation struct {
	ID          string `json:"id" xml:"id,attr"`
	Name        string `json:"name" xml:"name,attr"`
	StreamURL   string `json:"streamUrl" xml:"streamUrl,attr"`
	HomePageURL string `json:"homePageUrl,omitempty" xml:"homePageUrl,attr,omitempty"`
}

// InternetRadioStations wraps getInternetRadioStations.
type InternetRadioStations struct {
	Stations []InternetRadioStation `json:"internetRadioStation" xml:"internetRadioStation"`
}

// Share is one public link. Soncore does not create them yet, so getShares
// always returns an empty list.
type Share struct {
	ID          string  `json:"id" xml:"id,attr"`
	URL         string  `json:"url" xml:"url,attr"`
	Description string  `json:"description,omitempty" xml:"description,attr,omitempty"`
	Username    string  `json:"username,omitempty" xml:"username,attr,omitempty"`
	Created     string  `json:"created" xml:"created,attr"`
	Expires     string  `json:"expires,omitempty" xml:"expires,attr,omitempty"`
	LastVisited string  `json:"lastVisited,omitempty" xml:"lastVisited,attr,omitempty"`
	VisitCount  int     `json:"visitCount,omitempty" xml:"visitCount,attr,omitempty"`
	Entries     []Child `json:"entry,omitempty" xml:"entry,omitempty"`
}

// Shares wraps getShares.
type Shares struct {
	Items []Share `json:"share" xml:"share"`
}

// PodcastChannel is one subscribed feed. Podcasts are not implemented; the
// element exists so a client sees "none subscribed" instead of an error.
type PodcastChannel struct {
	ID               string           `json:"id" xml:"id,attr"`
	URL              string           `json:"url" xml:"url,attr"`
	Title            string           `json:"title,omitempty" xml:"title,attr,omitempty"`
	Description      string           `json:"description,omitempty" xml:"description,attr,omitempty"`
	CoverArt         string           `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	OriginalImageURL string           `json:"originalImageUrl,omitempty" xml:"originalImageUrl,attr,omitempty"`
	Status           string           `json:"status" xml:"status,attr"`
	ErrorMessage     string           `json:"errorMessage,omitempty" xml:"errorMessage,attr,omitempty"`
	Episodes         []PodcastEpisode `json:"episode,omitempty" xml:"episode,omitempty"`
}

// PodcastEpisode is one episode of a channel.
type PodcastEpisode struct {
	ID          string `json:"id" xml:"id,attr"`
	ChannelID   string `json:"channelId" xml:"channelId,attr"`
	Title       string `json:"title,omitempty" xml:"title,attr,omitempty"`
	Description string `json:"description,omitempty" xml:"description,attr,omitempty"`
	PublishDate string `json:"publishDate,omitempty" xml:"publishDate,attr,omitempty"`
	Status      string `json:"status" xml:"status,attr"`
	StreamURL   string `json:"streamUrl,omitempty" xml:"streamUrl,attr,omitempty"`
	CoverArt    string `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
}

// Podcasts wraps getPodcasts.
type Podcasts struct {
	Channels []PodcastChannel `json:"channel" xml:"channel"`
}

// NewestPodcasts wraps getNewestPodcasts.
type NewestPodcasts struct {
	Episodes []PodcastEpisode `json:"episode" xml:"episode"`
}

// Videos wraps getVideos. Soncore indexes audio only.
type Videos struct {
	Videos []Child `json:"video" xml:"video"`
}

// ChatMessage is one entry of the deprecated Subsonic chat. Time is Unix
// milliseconds, as the spec requires.
type ChatMessage struct {
	Username string `json:"username" xml:"username,attr"`
	Time     int64  `json:"time" xml:"time,attr"`
	Message  string `json:"message" xml:"message,attr"`
}

// ChatMessages wraps getChatMessages.
type ChatMessages struct {
	Items []ChatMessage `json:"chatMessage" xml:"chatMessage"`
}
