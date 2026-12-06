package opensubsonic

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"soncore/internal/auth"
	"soncore/internal/db"
	"soncore/internal/scrobble"
	"soncore/internal/webui"
)

const (
	// infoCacheTTL keeps Last.fm traffic to one call per artist per day.
	infoCacheTTL = 24 * time.Hour
	// infoNegativeTTL is shorter: a biography may appear later, but repeated
	// unknown-artist requests should not hit the network every time.
	infoNegativeTTL = time.Hour
	// infoTimeout bounds the extra latency getArtistInfo2 may add.
	infoTimeout = 4 * time.Second
	// similarArtistLimit keeps the payload small; clients show a shelf.
	similarArtistLimit = 12
)

// infoEntry caches one Last.fm enrichment result. A nil payload with an expiry
// remembers a miss.
type infoEntry struct {
	artist  *scrobble.ArtistInfo
	album   *scrobble.AlbumInfo
	expires time.Time
}

func (h *Handler) getArtistInfo(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.artistInfo(w, r, q, false)
}

func (h *Handler) getArtistInfo2(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.artistInfo(w, r, q, true)
}

func (h *Handler) artistInfo(w http.ResponseWriter, r *http.Request, q params, modern bool) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	artist, err := h.DB.GetArtist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	out := &ArtistInfo{}
	if src := h.cachedArtistInfo(r, artist.Name); src != nil {
		out.Biography = src.Biography
		out.MusicBrainzID = src.MBID
		out.LastFmURL = src.URL
		out.SmallImageURL, out.MediumImageURL, out.LargeImageURL = src.Image, src.Image, src.Image
		for _, similar := range src.Similar {
			if len(out.SimilarArtist) >= similarArtistLimit {
				break
			}
			local, err := h.DB.GetArtistByName(r.Context(), similar.Name)
			if err != nil {
				continue
			}
			out.SimilarArtist = append(out.SimilarArtist, toArtist(*local))
		}
	}

	env := NewEnvelope()
	if modern {
		env.ArtistInfo2 = out
	} else {
		env.ArtistInfo = out
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getAlbumInfo(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.albumInfo(w, r, q, false)
}

func (h *Handler) getAlbumInfo2(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	h.albumInfo(w, r, q, true)
}

func (h *Handler) albumInfo(w http.ResponseWriter, r *http.Request, q params, modern bool) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	album, err := h.DB.GetAlbum(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	out := &AlbumInfo{}
	if src := h.cachedAlbumInfo(r, album.ArtistName, album.Name); src != nil {
		out.Notes = src.Notes
		out.MusicBrainzID = src.MBID
		out.LastFmURL = src.URL
		out.SmallImageURL, out.MediumImageURL, out.LargeImageURL = src.Image, src.Image, src.Image
	}
	// Self-hosted installations care about the library's own scans; fall back
	// to the local cover so the info panel is never blank.
	if out.LargeImageURL == "" && album.CoverArt != "" {
		out.SmallImageURL, out.MediumImageURL, out.LargeImageURL = h.absoluteURL(r, "/rest/getCoverArt?id="+url.QueryEscape(album.CoverArt)),
			h.absoluteURL(r, "/rest/getCoverArt?id="+url.QueryEscape(album.CoverArt)),
			h.absoluteURL(r, "/rest/getCoverArt?id="+url.QueryEscape(album.CoverArt))
	}

	env := NewEnvelope()
	if modern {
		env.AlbumInfo2 = out
	} else {
		env.AlbumInfo = out
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getBookmarks lists the caller's saved playback positions.
func (h *Handler) getBookmarks(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	saved, err := h.DB.ListBookmarks(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tracks := make([]db.Track, 0, len(saved))
	for _, b := range saved {
		tracks = append(tracks, b.Track)
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	env := NewEnvelope()
	out := &Bookmarks{Items: make([]Bookmark, 0, len(saved))}
	for i, b := range saved {
		b.Track = tracks[i]
		out.Items = append(out.Items, Bookmark{
			Entry:    toChild(b.Track),
			Position: b.PositionMS,
			Username: p.User.Username,
			Comment:  b.Comment,
			Created:  ISO(b.CreatedAt),
		})
	}
	env.Bookmarks = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getAvatar serves the application icon as every account's avatar.
func (h *Handler) getAvatar(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	png, ok := webui.Avatar()
	if !ok {
		WriteError(w, r, ErrNotFound, "No avatar", h.Cfg.DefaultFormat)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(png)
}

func (h *Handler) cachedArtistInfo(r *http.Request, name string) *scrobble.ArtistInfo {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	key := "artist\x00" + strings.ToLower(name)
	if entry, ok := h.infoLookup(key); ok {
		return entry.artist
	}

	var info *scrobble.ArtistInfo
	if client := h.lastFM(); client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), infoTimeout)
		defer cancel()
		got, err := client.ArtistInfo(ctx, name)
		if err != nil {
			h.warnLastFMOnce(err)
			h.Log.Debug("last.fm artist info", "artist", name, "err", err)
		} else {
			info = got
		}
	}
	h.infoStore(key, infoEntry{artist: info, expires: h.infoExpiry(info != nil)})
	return info
}

func (h *Handler) cachedAlbumInfo(r *http.Request, artist, album string) *scrobble.AlbumInfo {
	if strings.TrimSpace(artist) == "" || strings.TrimSpace(album) == "" {
		return nil
	}
	key := "album\x00" + strings.ToLower(artist) + "\x00" + strings.ToLower(album)
	if entry, ok := h.infoLookup(key); ok {
		return entry.album
	}

	var info *scrobble.AlbumInfo
	if client := h.lastFM(); client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), infoTimeout)
		defer cancel()
		got, err := client.AlbumInfo(ctx, artist, album)
		if err != nil {
			h.warnLastFMOnce(err)
			h.Log.Debug("last.fm album info", "artist", artist, "album", album, "err", err)
		} else {
			info = got
		}
	}
	h.infoStore(key, infoEntry{album: info, expires: h.infoExpiry(info != nil)})
	return info
}

// warnLastFMOnce surfaces a permanent Last.fm failure (bad key, or a key whose
// owner has no Pro subscription, which the wiki methods require). Without it
// every artist page is silently blank and the reason is invisible.
func (h *Handler) warnLastFMOnce(err error) {
	var apiErr *scrobble.APIError
	if !errors.As(err, &apiErr) || !apiErr.Permanent() {
		return
	}
	h.infoWarn.Do(func() {
		h.Log.Warn("last.fm info unavailable; artist and album info will be empty",
			"err", err)
	})
}

func (h *Handler) infoExpiry(hit bool) time.Time {
	if hit {
		return time.Now().Add(infoCacheTTL)
	}
	return time.Now().Add(infoNegativeTTL)
}

func (h *Handler) infoLookup(key string) (infoEntry, bool) {
	h.infoMu.Lock()
	defer h.infoMu.Unlock()
	entry, ok := h.infoCache[key]
	if !ok || time.Now().After(entry.expires) {
		return infoEntry{}, false
	}
	return entry, true
}

func (h *Handler) infoStore(key string, entry infoEntry) {
	h.infoMu.Lock()
	defer h.infoMu.Unlock()
	if h.infoCache == nil {
		h.infoCache = make(map[string]infoEntry)
	}
	h.infoCache[key] = entry
}

func (h *Handler) lastFM() *scrobble.Client {
	if h.Scrobbler == nil {
		return nil
	}
	if h.Scrobbler.Client == nil || h.Scrobbler.Client.APIKey == "" {
		return nil
	}
	return h.Scrobbler.Client
}

// absoluteURL renders a link clients can follow. Behind NGINX the public
// scheme is https even though the process listens on http.
func (h *Handler) absoluteURL(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if h.Cfg.TrustProxy {
		if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
			scheme = proto
		}
	}
	return scheme + "://" + r.Host + path
}
