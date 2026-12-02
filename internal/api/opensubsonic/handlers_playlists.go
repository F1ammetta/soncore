package opensubsonic

import (
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"

	"github.com/google/uuid"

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
		out.Playlists = append(out.Playlists, playlistPayload(pl))
	}
	env := NewEnvelope()
	env.Playlists = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getPlaylist(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	h.respondPlaylist(w, r, id)
}

func (h *Handler) createPlaylist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	name := q.str("name", "")
	if name == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: name", h.Cfg.DefaultFormat)
		return
	}
	id := q.str("playlistId", uuid.NewString())
	if err := h.DB.CreatePlaylist(r.Context(), id, p.User.ID, name, q.str("comment", ""), q.list("songId")); err != nil {
		h.fail(w, r, err)
		return
	}
	h.respondPlaylist(w, r, id)
}

func (h *Handler) updatePlaylist(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("playlistId", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: playlistId", h.Cfg.DefaultFormat)
		return
	}
	var remove []int
	for _, raw := range q.list("songIndexToRemove") {
		if n, err := strconv.Atoi(raw); err == nil {
			remove = append(remove, n)
		}
	}
	if err := h.DB.UpdatePlaylist(r.Context(), id, q.str("name", ""), q.str("comment", ""),
		q.list("songIdToAdd"), remove); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) deletePlaylist(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.DeletePlaylist(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) respondPlaylist(w http.ResponseWriter, r *http.Request, id string) {
	pl, tracks, err := h.DB.GetPlaylist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := playlistPayload(*pl)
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
	fmt.Fprintf(h, "%s|%d|%d|%s", pl.ID, pl.UpdatedAt, pl.SongCount, pl.Name)
	return fmt.Sprintf("%08x", h.Sum32())
}

// playlistCoverID is the id clients pass to getCoverArt.
//
// It is deliberately the bare playlist id. Symfonium (15.x) asks for
// `pl-<playlistId>` regardless of the value returned here, so a suffix would
// only produce errors for the one client that reads this field.
func playlistCoverID(pl db.Playlist) string {
	return "pl-" + pl.ID
}

func playlistPayload(pl db.Playlist) Playlist {
	out := Playlist{
		ID:        pl.ID,
		Name:      pl.Name,
		Comment:   pl.Comment,
		Owner:     pl.Owner,
		SongCount: pl.SongCount,
		Duration:  int(pl.DurationMS / 1000),
		Created:   ISO(pl.CreatedAt),
		Changed:   ISO(pl.UpdatedAt),
		CoverArt:  playlistCoverID(pl),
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
