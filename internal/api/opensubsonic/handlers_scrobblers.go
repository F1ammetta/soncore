package opensubsonic

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"soncore/internal/db"
	"soncore/internal/scrobble"
)

// apiScrobblerStatus reports linking state for the current user.
func (h *Handler) apiScrobblerStatus(w http.ResponseWriter, r *http.Request) {
	configured := h.Scrobbler != nil && h.Scrobbler.Configured()
	resp := map[string]any{
		"lastfm": map[string]any{"configured": configured, "connected": false},
	}
	if configured {
		connected, username, err := h.Scrobbler.Status(r.Context(), userID(r.Context()))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		resp["lastfm"] = map[string]any{
			"configured": true,
			"connected":  connected,
			"username":   username,
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// apiScrobblerConnect starts the Last.fm auth flow and returns the URL the
// browser must visit.
func (h *Handler) apiScrobblerConnect(w http.ResponseWriter, r *http.Request) {
	if h.Scrobbler == nil || !h.Scrobbler.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "last.fm is not configured (set SONCORE_LASTFM_API_KEY and SONCORE_LASTFM_SECRET)",
		})
		return
	}
	link, err := h.Scrobbler.ConnectURL(r.Context(), userID(r.Context()), h.lastFMCallbackURL(r))
	if err != nil {
		h.Log.Warn("last.fm connect", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not reach last.fm"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

// lastFMCallbackURL builds the absolute callback Last.fm should return to.
// SONCORE_PUBLIC_URL wins; otherwise derive it from the request (and the
// proxy headers when trusted). Passing `cb` makes the redirect work even when
// the API account's registered callback points somewhere else.
func (h *Handler) lastFMCallbackURL(r *http.Request) string {
	base := h.Cfg.PublicURL
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		host := r.Host
		if h.Cfg.TrustProxy {
			if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
				scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
			}
			if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
				host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
			}
		}
		base = scheme + "://" + host
	}
	return strings.TrimRight(base, "/") + "/api/scrobblers/lastfm/callback"
}

// apiScrobblerCallback completes the flow. It is unauthenticated by design:
// Last.fm redirects the browser here from another site, so the SameSite=Strict
// session cookie is not sent. The single-use token carries the identity.
func (h *Handler) apiScrobblerCallback(w http.ResponseWriter, r *http.Request) {
	if h.Scrobbler == nil || !h.Scrobbler.Configured() {
		http.Redirect(w, r, "/connections?lastfm=error", http.StatusFound)
		return
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Redirect(w, r, "/connections?lastfm=error", http.StatusFound)
		return
	}
	username, err := h.Scrobbler.CompleteConnect(r.Context(), token)
	if err != nil {
		h.Log.Warn("last.fm callback", "err", err)
		http.Redirect(w, r, "/connections?lastfm=error", http.StatusFound)
		return
	}
	h.Log.Info("last.fm connected", "account", username)
	http.Redirect(w, r, "/connections?lastfm=connected", http.StatusFound)
}

// apiScrobblerComplete finishes the flow with a token the user copied from
// last.fm. This is the fallback when the app's registered callback points
// somewhere else (Last.fm ties it to the API account, and new API accounts now
// require Pro).
func (h *Handler) apiScrobblerComplete(w http.ResponseWriter, r *http.Request) {
	if h.Scrobbler == nil || !h.Scrobbler.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "last.fm is not configured"})
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	token := strings.TrimSpace(req.Token)
	// Paste-friendly: accept the whole redirect URL.
	if i := strings.Index(token, "token="); i >= 0 {
		token = token[i+len("token="):]
		if j := strings.IndexAny(token, "&#"); j >= 0 {
			token = token[:j]
		}
	}
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token is required"})
		return
	}
	username, err := h.Scrobbler.CompleteConnect(r.Context(), token)
	if err != nil {
		h.Log.Warn("last.fm token completion", "err", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "that token is not valid any more — start the connection again",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"username": username})
}

// apiScrobblerDisconnect unlinks the current user's Last.fm account.
func (h *Handler) apiScrobblerDisconnect(w http.ResponseWriter, r *http.Request) {
	if h.Scrobbler == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := h.Scrobbler.Disconnect(r.Context(), userID(r.Context())); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// forwardScrobble queues a completed play for external delivery.
//
// positionMS is 0 for a Subsonic scrobble (the client sends it only after its
// own threshold) and the reported position for playbackReport. Last.fm expects
// a play to be at least half-finished or four minutes long.
func (h *Handler) forwardScrobble(ctx context.Context, uid, trackID string, positionMS int64) {
	if h.Scrobbler == nil || !h.Scrobbler.Configured() {
		return
	}
	track, err := h.DB.GetTrack(ctx, trackID)
	if err != nil {
		return
	}
	if positionMS > 0 {
		half := track.DurationMS / 2
		if positionMS < half && positionMS < 240_000 {
			return
		}
	}
	t := scrobble.Track{
		Artist:      track.ArtistName,
		Title:       track.Title,
		Album:       track.AlbumName,
		DurationSec: int(track.DurationMS / 1000),
		StartedAt:   time.Now().Unix(),
	}
	if err := h.Scrobbler.Enqueue(ctx, uid, t); err != nil && !errors.Is(err, db.ErrNotFound) {
		h.Log.Warn("scrobble enqueue", "user", uid, "err", err)
	}
}

// forwardNowPlaying pushes the "scrobbling now" line without blocking the
// request path.
func (h *Handler) forwardNowPlaying(ctx context.Context, uid, trackID string) {
	if h.Scrobbler == nil || !h.Scrobbler.Configured() {
		return
	}
	track, err := h.DB.GetTrack(ctx, trackID)
	if err != nil {
		return
	}
	t := scrobble.Track{
		Artist:      track.ArtistName,
		Title:       track.Title,
		Album:       track.AlbumName,
		DurationSec: int(track.DurationMS / 1000),
	}
	go func() {
		callCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		h.Scrobbler.NowPlaying(callCtx, uid, t)
	}()
}
