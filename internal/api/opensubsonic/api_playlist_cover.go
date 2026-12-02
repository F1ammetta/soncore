package opensubsonic

import (
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"soncore/internal/auth"
)

// apiPlaylistCover stores or removes a custom cover for one playlist:
//
//	PUT    /api/playlists/{id}/cover   body: image bytes, Content-Type: image/*
//	DELETE /api/playlists/{id}/cover
//
// Only the owner or an admin may change it. Without a custom cover a playlist
// shows the composed 2x2 collage, so DELETE simply returns to that.
func (h *Handler) apiPlaylistCover(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	id := chi.URLParam(r, "id")
	pl, _, err := h.DB.GetPlaylist(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "playlist not found"})
		return
	}
	if !claims.Admin && !strings.EqualFold(pl.Owner, claims.Name) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not your playlist"})
		return
	}

	if r.Method == http.MethodDelete {
		if err := h.Art.ClearPlaylistCover(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if err := h.DB.TouchPlaylist(r.Context(), id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"coverArt": h.playlistCoverID(*pl), "custom": false})
		return
	}

	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "image/") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send the image with an image/* Content-Type"})
		return
	}
	// 8 MB matches the artwork limit; the upload is validated again by the
	// image decoder before it is accepted.
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "cover image too large (8 MB max)"})
		return
	}
	if err := h.Art.SetPlaylistCover(id, data); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := h.DB.TouchPlaylist(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.Log.Info("playlist cover updated", "playlist", id, "by", claims.Name, "bytes", len(data))
	if fresh, _, err := h.DB.GetPlaylist(r.Context(), id); err == nil {
		pl = fresh
	}
	writeJSON(w, http.StatusOK, map[string]any{"coverArt": h.playlistCoverID(*pl), "custom": true})
}
