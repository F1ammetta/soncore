package opensubsonic

import (
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"

	"soncore/internal/auth"
	"soncore/internal/db"
)

func (h *Handler) getPlaylists(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	lists, err := h.DB.ListPlaylists(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := &Playlists{Playlists: make([]Playlist, 0, len(lists))}
	for _, pl := range lists {
		out.Playlists = append(out.Playlists, h.playlistPayload(pl))
	}
	env := NewEnvelope()
	env.Playlists = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getPlaylist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	h.respondPlaylist(w, r, p.User.ID, id)
}

func (h *Handler) createPlaylist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	name := q.str("name", "")
	if name == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: name", h.Cfg.DefaultFormat)
		return
	}
	id := q.str("playlistId", db.NewID("p"))
	songs := q.list("songId")
	if len(songs) > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many songs in one request", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.CreatePlaylist(r.Context(), id, p.User.ID, name, q.str("comment", ""), songs); err != nil {
		h.fail(w, r, err)
		return
	}
	h.respondPlaylist(w, r, p.User.ID, id)
}

func (h *Handler) updatePlaylist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("playlistId", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: playlistId", h.Cfg.DefaultFormat)
		return
	}
	rawRemove := q.list("songIndexToRemove")
	add := q.list("songIdToAdd")
	if len(rawRemove) > maxListIDs || len(add) > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many playlist changes in one request", h.Cfg.DefaultFormat)
		return
	}
	var remove []int
	for _, raw := range rawRemove {
		if n, err := strconv.Atoi(raw); err == nil {
			remove = append(remove, n)
		}
	}
	if err := h.DB.UpdatePlaylist(r.Context(), id, p.User.ID, p.User.IsAdmin, q.str("name", ""), q.str("comment", ""),
		add, remove); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) deletePlaylist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.DeletePlaylist(r.Context(), id, p.User.ID, p.User.IsAdmin); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) respondPlaylist(w http.ResponseWriter, r *http.Request, uid, id string) {
	pl, tracks, err := h.DB.GetPlaylistFor(r.Context(), id, uid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), uid, tracks)
	out := h.playlistPayload(*pl)
	for _, t := range tracks {
		out.Entries = append(out.Entries, toChild(t))
	}
	env := NewEnvelope()
	env.Playlist = &out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// playlistCoverHash fingerprints what the cover would show. It is part of the
// cover id so a regenerated playlist gets a new URL instead of being masked by
// the immutable cache.
func playlistCoverHash(pl db.Playlist) string {
	h := fnv.New32a()
	// v3: fewer than four covers now use full 1:1 quadrants instead of cropped
	// strips, so every generated cover URL must change once.
	fmt.Fprintf(h, "v3|%s|%d|%d|%s", pl.ID, pl.UpdatedAt, pl.SongCount, pl.Name)
	return fmt.Sprintf("%08x", h.Sum32())
}

// playlistCoverID is the id clients pass to getCoverArt.
//
// It carries a content hash (`pl-<id>-<hash>`), because a cover id must be
// immutable: a client that caches `pl-<id>` would keep showing the old collage
// after a custom image is uploaded. The bare `pl-<id>` form is still accepted
// by getCoverArt for clients that build it themselves.
func (h *Handler) playlistCoverID(pl db.Playlist) string {
	if hash, ok := h.Art.PlaylistCoverHash(pl.ID); ok {
		return "pl-" + pl.ID + "-" + hash
	}
	return "pl-" + pl.ID + "-" + playlistCoverHash(pl)
}

func (h *Handler) playlistPayload(pl db.Playlist) Playlist {
	out := Playlist{
		ID:        pl.ID,
		Name:      pl.Name,
		Comment:   pl.Comment,
		Owner:     pl.Owner,
		SongCount: pl.SongCount,
		Duration:  int(pl.DurationMS / 1000),
		Created:   ISO(pl.CreatedAt),
		Changed:   ISO(pl.UpdatedAt),
		CoverArt:  h.playlistCoverID(pl),
	}
	if pl.Generated {
		// Recommendations are rewritten by the scheduler; editing them in a
		// client would be lost on the next refresh.
		out.Readonly = true
		if pl.GeneratedAt > 0 && pl.RefreshIntervalMins > 0 {
			out.ValidUntil = ISO(pl.GeneratedAt + int64(pl.RefreshIntervalMins)*60)
		}
	}
	return out
}
