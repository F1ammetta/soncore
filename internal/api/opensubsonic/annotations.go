package opensubsonic

import (
	"context"

	"soncore/internal/db"
)

// Stars and ratings are per user. The row structs still carry the legacy global
// columns, so every read path that serialises them overlays the caller's
// annotations here. An unannotated item explicitly clears the global value: a
// star from another account must never leak into this user's payload.

func (h *Handler) annotateTracks(ctx context.Context, uid string, tracks []db.Track) {
	if uid == "" || len(tracks) == 0 {
		return
	}
	ids := make([]string, len(tracks))
	for i := range tracks {
		ids[i] = tracks[i].ID
	}
	ann, err := h.DB.Annotations(ctx, uid, "track", ids)
	if err != nil {
		h.Log.Warn("annotations: tracks", "err", err)
		return
	}
	for i := range tracks {
		if a, ok := ann[tracks[i].ID]; ok {
			tracks[i].StarredAt = a.StarredAt
			tracks[i].Rating = a.Rating
		} else {
			tracks[i].StarredAt = nil
			tracks[i].Rating = 0
		}
	}
}

func (h *Handler) annotateAlbums(ctx context.Context, uid string, albums []db.Album) {
	if uid == "" || len(albums) == 0 {
		return
	}
	ids := make([]string, len(albums))
	for i := range albums {
		ids[i] = albums[i].ID
	}
	ann, err := h.DB.Annotations(ctx, uid, "album", ids)
	if err != nil {
		h.Log.Warn("annotations: albums", "err", err)
		return
	}
	for i := range albums {
		if a, ok := ann[albums[i].ID]; ok {
			albums[i].StarredAt = a.StarredAt
		} else {
			albums[i].StarredAt = nil
		}
	}
}

func (h *Handler) annotateArtists(ctx context.Context, uid string, artists []db.Artist) {
	if uid == "" || len(artists) == 0 {
		return
	}
	ids := make([]string, len(artists))
	for i := range artists {
		ids[i] = artists[i].ID
	}
	ann, err := h.DB.Annotations(ctx, uid, "artist", ids)
	if err != nil {
		h.Log.Warn("annotations: artists", "err", err)
		return
	}
	for i := range artists {
		if a, ok := ann[artists[i].ID]; ok {
			artists[i].StarredAt = a.StarredAt
		} else {
			artists[i].StarredAt = nil
		}
	}
}

// annotateChildren overlays annotations on already-converted SonicMatch
// entries (the similarity endpoints build Child values inside helpers).
func (h *Handler) annotateChildren(ctx context.Context, uid string, entries []SonicMatch) {
	if uid == "" || len(entries) == 0 {
		return
	}
	ids := make([]string, len(entries))
	for i := range entries {
		ids[i] = entries[i].Entry.ID
	}
	ann, err := h.DB.Annotations(ctx, uid, "track", ids)
	if err != nil {
		h.Log.Warn("annotations: sonic", "err", err)
		return
	}
	for i := range entries {
		a, ok := ann[entries[i].Entry.ID]
		if !ok {
			entries[i].Entry.Starred = ""
			entries[i].Entry.UserRating = 0
			continue
		}
		entries[i].Entry.Starred = ISOPtr(a.StarredAt)
		entries[i].Entry.UserRating = a.Rating
	}
}

// annotateAlbum and annotateArtist are the single-row forms.
func (h *Handler) annotateAlbum(ctx context.Context, uid string, album *db.Album) {
	if album == nil {
		return
	}
	list := []db.Album{*album}
	h.annotateAlbums(ctx, uid, list)
	*album = list[0]
}

func (h *Handler) annotateArtist(ctx context.Context, uid string, artist *db.Artist) {
	if artist == nil {
		return
	}
	list := []db.Artist{*artist}
	h.annotateArtists(ctx, uid, list)
	*artist = list[0]
}
