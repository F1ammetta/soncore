package scanner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhowden/tag"

	"soncore/internal/db"
)

// parsedTrack is the scanner's internal hand-off between parse workers and the
// single DB writer.
type parsedTrack struct {
	Track db.Track

	ArtistID      string
	ArtistName    string
	ArtistSort    string
	AlbumArtistID string
	AlbumArtist   string
	AlbumID       string
	AlbumName     string
	AlbumSort     string
	Genre         string
	Year          int

	err error
}

// parseFile reads tags and probes technical metadata for one audio file.
func (s *Scanner) parseFile(ctx context.Context, entry fileEntry) (parsedTrack, error) {
	var p parsedTrack

	meta := readTags(entry.Path)

	title := meta.Title
	if title == "" {
		title = fallbackTitle(entry.Path)
	}
	artist := meta.Artist
	if artist == "" {
		artist = fallbackArtist(entry.Path)
	}
	if artist == "" {
		artist = "Unknown Artist"
	}
	albumArtist := meta.AlbumArtist
	if albumArtist == "" {
		albumArtist = artist
	}
	album := meta.Album
	if album == "" {
		album = "Unknown Album"
	}
	genre := meta.Genre

	probe, err := probeFile(ctx, s.Cfg.FFprobePath, entry.Path)
	if err != nil {
		// A missing/failed ffprobe must not block indexing: tags alone are
		// enough for playback, and the UI can show a zero duration.
		s.Log.Debug("ffprobe failed", "path", entry.Path, "err", err)
	}

	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(entry.Path)), ".")
	if probe.Codec != "" {
		format = probe.Codec
	}

	durationMS := probe.DurationMS
	// ffprobe reports bits/s; Subsonic's bitRate is kbps.
	bitrate := probe.BitRate / 1000
	if durationMS == 0 && probe.BitRate > 0 && entry.Size > 0 {
		durationMS = entry.Size * 8 * 1000 / int64(probe.BitRate)
	}
	if bitrate == 0 && durationMS > 0 && entry.Size > 0 {
		bitrate = int(entry.Size * 8 / (durationMS / 1000) / 1000)
	}

	aid := artistID(artist)
	aaid := artistID(albumArtist)
	alid := albumID(albumArtist, album)

	p.Track = db.Track{
		ID:            s.trackID(entry.Path),
		AlbumID:       alid,
		ArtistID:      aid,
		AlbumArtistID: aaid,
		Title:         title,
		SortTitle:     title,
		TrackNumber:   meta.Track,
		DiscNumber:    max(1, meta.Disc),
		Year:          meta.Year,
		Genre:         genre,
		DurationMS:    durationMS,
		Bitrate:       bitrate,
		SampleRate:    probe.SampleRate,
		Channels:      probe.Channels,
		BitDepth:      probe.BitDepth,
		Format:        format,
		FilePath:      entry.Path,
		FileMTime:     entry.MTime,
		FileSize:      entry.Size,
		ReplayGainDB:  meta.ReplayGainDB,
	}
	p.ArtistID = aid
	p.ArtistName = artist
	p.ArtistSort = artist
	p.AlbumArtistID = aaid
	p.AlbumArtist = albumArtist
	p.AlbumID = alid
	p.AlbumName = album
	p.AlbumSort = album
	p.Genre = genre
	p.Year = meta.Year
	return p, nil
}

type tagMetadata struct {
	Title        string
	Artist       string
	Album        string
	AlbumArtist  string
	Genre        string
	Track        int
	Disc         int
	Year         int
	ReplayGainDB *float64
}

func readTags(path string) tagMetadata {
	var out tagMetadata
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	m, err := tag.ReadFrom(f)
	if err != nil {
		return out
	}
	out.Title = strings.TrimSpace(m.Title())
	out.Artist = strings.TrimSpace(m.Artist())
	out.Album = strings.TrimSpace(m.Album())
	out.AlbumArtist = strings.TrimSpace(m.AlbumArtist())
	out.Genre = strings.TrimSpace(m.Genre())
	out.Track, _ = m.Track()
	out.Disc, _ = m.Disc()
	out.Year = m.Year()

	for key, value := range m.Raw() {
		if strings.EqualFold(key, "REPLAYGAIN_TRACK_GAIN") {
			raw, ok := value.(string)
			if !ok {
				continue
			}
			if gain := parseGain(raw); gain != nil {
				out.ReplayGainDB = gain
			}
		}
	}
	return out
}

// parseGain parses "-7.23 dB" into -7.23.
func parseGain(raw string) *float64 {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "dB"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "db"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

// fallbackTitle derives a title from the filename, splitting "Artist - Title".
func fallbackTitle(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	base = strings.TrimSpace(base)
	if i := strings.Index(base, " - "); i > 0 && i < len(base)-3 {
		return strings.TrimSpace(base[i+3:])
	}
	return base
}

// fallbackArtist derives an artist from the filename when tags are absent.
func fallbackArtist(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if i := strings.Index(base, " - "); i > 0 {
		return strings.TrimSpace(base[:i])
	}
	return ""
}
