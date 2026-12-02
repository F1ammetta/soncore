package opensubsonic

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"soncore/internal/artwork"
	"soncore/internal/auth"
	"soncore/internal/db"
)

func (h *Handler) stream(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.serveAudio(w, r, q, false)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.serveAudio(w, r, q, true)
}

func (h *Handler) transcodeStream(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.serveAudio(w, r, q, false)
}

// serveAudio streams a track either directly (Range-capable) or through ffmpeg
// when a different output format is requested.
func (h *Handler) serveAudio(w http.ResponseWriter, r *http.Request, q params, attachment bool) {
	id := q.str("id", q.str("mediaId", ""))
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}

	track, err := h.DB.GetTrack(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	format := strings.ToLower(q.str("format", ""))
	sourceSuffix := suffixFor(track.FilePath)
	wantTranscode := format != "" && format != sourceSuffix

	// The player's own parameters are the only view the server has into a
	// "nothing plays" report: log them at debug level.
	h.Log.Debug("stream request", "id", track.ID, "suffix", sourceSuffix,
		"format", format, "max_bit_rate", q.str("maxBitRate", ""),
		"range", r.Header.Get("Range"), "client", q.str("c", ""))

	if wantTranscode {
		h.streamTranscoded(w, r, track, format, q.int("maxBitRate", 0), q.int64("offset", 0))
		return
	}

	f, err := os.Open(track.FilePath)
	if err != nil {
		h.Log.Error("open track", "path", track.FilePath, "err", err)
		WriteError(w, r, ErrNotFound, "File is no longer available", h.Cfg.DefaultFormat)
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		h.fail(w, r, err)
		return
	}

	w.Header().Set("Content-Type", contentTypeFor(track.FilePath))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("ETag", fmt.Sprintf(`"%s-%d-%d"`, track.ID, track.FileMTime, track.FileSize))
	if attachment {
		w.Header().Set("Content-Disposition",
			fmt.Sprintf(`attachment; filename="%s"`, sanitizeFilename(track.ArtistName+" - "+track.Title+"."+sourceSuffix)))
	}

	http.ServeContent(w, r, filepath.Base(track.FilePath), st.ModTime(), f)
}

func (h *Handler) streamTranscoded(w http.ResponseWriter, r *http.Request, track *db.Track, format string, maxBitRate int, offsetSec int64) {
	args := []string{"-v", "error", "-nostdin"}
	if offsetSec > 0 {
		args = append(args, "-ss", strconv.FormatInt(offsetSec, 10))
	}
	args = append(args, "-i", track.FilePath)
	// Drop embedded cover art and any non-audio streams: without this, ffmpeg
	// copies the FLAC's picture into the MP3 ID3 tag, inflating every stream
	// by megabytes and blowing past maxBitRate.
	args = append(args, "-vn")

	bitrate := maxBitRate
	switch format {
	case "mp3":
		if bitrate <= 0 || bitrate > 320 {
			bitrate = 192
		}
		args = append(args, "-c:a", "libmp3lame", "-b:a", strconv.Itoa(bitrate)+"k", "-f", "mp3")
		w.Header().Set("Content-Type", "audio/mpeg")
	case "opus", "ogg":
		if bitrate <= 0 || bitrate > 256 {
			bitrate = 128
		}
		args = append(args, "-c:a", "libopus", "-b:a", strconv.Itoa(bitrate)+"k", "-f", "ogg")
		w.Header().Set("Content-Type", "audio/ogg")
	case "aac", "m4a":
		if bitrate <= 0 || bitrate > 320 {
			bitrate = 192
		}
		args = append(args, "-c:a", "aac", "-b:a", strconv.Itoa(bitrate)+"k", "-f", "adts")
		w.Header().Set("Content-Type", "audio/aac")
	default:
		WriteError(w, r, ErrGeneric, "Unsupported transcode format: "+format, h.Cfg.DefaultFormat)
		return
	}
	args = append(args, "-")

	cmd := exec.CommandContext(r.Context(), h.Cfg.FFmpegPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		h.Log.Error("start ffmpeg", "err", err)
		WriteError(w, r, ErrGeneric, "Transcoder unavailable", h.Cfg.DefaultFormat)
		return
	}

	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Accept-Ranges", "none")
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, stdout); err != nil {
		// Client seeked/cancelled: expected, kill ffmpeg quietly.
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil {
		h.Log.Debug("ffmpeg finished with error", "err", err, "stderr", strings.TrimSpace(stderr.String()))
	}
}

func (h *Handler) getCoverArt(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	size := artwork.SizeFromParam(q.str("size", ""))

	if strings.HasPrefix(id, "pl-") {
		h.servePlaylistCover(w, r, id, size)
		return
	}

	cover, err := h.resolveCoverSource(r, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	path, err := h.Art.ResizedAlbum(r.Context(), cover.AlbumID, cover.TrackPath, cover.Artist, cover.Album, size)
	if err != nil {
		if errors.Is(err, artwork.ErrNotFound) {
			WriteError(w, r, ErrNotFound, "No cover art found", h.Cfg.DefaultFormat)
			return
		}
		h.Log.Warn("cover art", "album", cover.AlbumID, "err", err)
		WriteError(w, r, ErrGeneric, "Cover art unavailable", h.Cfg.DefaultFormat)
		return
	}

	h.serveArtFile(w, r, path, fmt.Sprintf(`"%s-%d"`, cover.AlbumID, size))
}

// servePlaylistCover renders the composed cover for a generated playlist. The
// id carries a content hash, so a stale id is a 404 rather than yesterday's art
// under a year-long cache.
func (h *Handler) servePlaylistCover(w http.ResponseWriter, r *http.Request, id string, size int) {
	// Accept both the bare id (`pl-<id>`, what Symfonium asks for) and an
	// optional `-<hash>` suffix (used by the web UI as an immutable URL). Ids
	// contain no hyphen, so the first one starts the hash.
	body := strings.TrimPrefix(id, "pl-")
	playlistID, want := body, ""
	if cut := strings.IndexByte(body, '-'); cut > 0 {
		playlistID, want = body[:cut], body[cut+1:]
	}

	pl, tracks, err := h.DB.GetPlaylist(r.Context(), playlistID)
	if err != nil {
		WriteError(w, r, ErrNotFound, "No cover art found", h.Cfg.DefaultFormat)
		return
	}

	// A user-supplied cover wins over the composed collage.
	if customHash, ok := h.Art.PlaylistCoverHash(playlistID); ok {
		if want != "" && want != customHash {
			WriteError(w, r, ErrNotFound, "Cover art changed", h.Cfg.DefaultFormat)
			return
		}
		path, _, err := h.Art.PlaylistCoverFile(r.Context(), playlistID, customHash, size)
		if err != nil {
			h.Log.Warn("playlist cover", "playlist", playlistID, "err", err)
			WriteError(w, r, ErrGeneric, "Cover art unavailable", h.Cfg.DefaultFormat)
			return
		}
		// A hashed id is content-addressed and may be cached forever; the bare
		// `pl-<id>` must revalidate, or a client would pin the old image.
		cacheControl := "public, max-age=0, must-revalidate"
		if want != "" {
			cacheControl = "public, max-age=31536000, immutable"
		}
		h.serveArtFileCached(w, r, path, fmt.Sprintf(`"pl-%s-%d"`, customHash, size), cacheControl)
		return
	}

	hash := playlistCoverHash(*pl)
	if want != "" && hash != want {
		WriteError(w, r, ErrNotFound, "Cover art changed", h.Cfg.DefaultFormat)
		return
	}

	sources := make([]artwork.CoverSource, 0, 4)
	for _, t := range tracks {
		if t.AlbumID == "" && t.FilePath == "" {
			continue
		}
		sources = append(sources, artwork.CoverSource{
			AlbumID: t.AlbumID, TrackPath: t.FilePath,
			Artist: t.ArtistName, Album: t.AlbumName,
		})
		if len(sources) == 4 {
			break
		}
	}

	path, err := h.Art.PlaylistCover(r.Context(), hash, sources, size)
	if err != nil {
		h.Log.Warn("playlist cover", "playlist", playlistID, "err", err)
		WriteError(w, r, ErrGeneric, "Cover art unavailable", h.Cfg.DefaultFormat)
		return
	}
	// Collage ids carry the playlist fingerprint when the client used one, so
	// a hashed URL is immutable; the bare id revalidates with the ETag.
	collageCache := "public, max-age=0, must-revalidate"
	if want != "" {
		collageCache = "public, max-age=31536000, immutable"
	}
	h.serveArtFileCached(w, r, path, fmt.Sprintf(`"pl-%s-%d"`, hash, size), collageCache)
}

// serveArtFile writes a cached image with the immutable caching policy covers
// have always used.
func (h *Handler) serveArtFile(w http.ResponseWriter, r *http.Request, path, etag string) {
	h.serveArtFileCached(w, r, path, etag, "public, max-age=31536000, immutable")
}

func (h *Handler) serveArtFileCached(w http.ResponseWriter, r *http.Request, path, etag, cacheControl string) {
	f, err := os.Open(path)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", imageContentType(path))
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
}

// coverRef is what the artwork cache needs: a path to inspect and the names
// for an online fallback.
type coverRef struct {
	AlbumID   string
	TrackPath string
	Artist    string
	Album     string
}

// resolveCoverSource maps an album, track, or artist id to a cover source.
func (h *Handler) resolveCoverSource(r *http.Request, id string) (coverRef, error) {
	if album, err := h.DB.GetAlbum(r.Context(), id); err == nil {
		path, err := h.DB.FirstTrackPathByAlbum(r.Context(), album.ID)
		if err != nil {
			return coverRef{}, err
		}
		return coverRef{AlbumID: album.ID, TrackPath: path, Artist: album.ArtistName, Album: album.Name}, nil
	}
	if track, err := h.DB.GetTrack(r.Context(), id); err == nil {
		return coverRef{
			AlbumID: track.AlbumID, TrackPath: track.FilePath,
			Artist: track.ArtistName, Album: track.AlbumName,
		}, nil
	}
	if artist, err := h.DB.GetArtist(r.Context(), id); err == nil {
		albumID, err := h.DB.FirstAlbumIDByArtist(r.Context(), artist.ID)
		if err != nil {
			return coverRef{}, err
		}
		path, err := h.DB.FirstTrackPathByAlbum(r.Context(), albumID)
		if err != nil {
			return coverRef{}, err
		}
		album, err := h.DB.GetAlbum(r.Context(), albumID)
		if err != nil {
			return coverRef{}, err
		}
		return coverRef{AlbumID: albumID, TrackPath: path, Artist: album.ArtistName, Album: album.Name}, nil
	}
	return coverRef{}, db.ErrNotFound
}

func (h *Handler) transcodeDecision(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("id", q.str("mediaId", ""))
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	track, err := h.DB.GetTrack(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	format := strings.ToLower(q.str("format", ""))
	decision := &TranscodeDecision{CanDirectPlay: true, CanTranscode: true}
	if format != "" && format != suffixFor(track.FilePath) {
		decision.CanDirectPlay = false
		decision.TranscodeReason = "client requested " + format
		decision.TranscodeParams = &TranscodeParams{Format: format, MaxBitRate: q.int("maxBitRate", 0)}
	}
	env := NewEnvelope()
	env.TranscodeDecision = decision
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func imageContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

func sanitizeFilename(s string) string {
	s = strings.ReplaceAll(s, `"`, "'")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "/", "-")
	return s
}
