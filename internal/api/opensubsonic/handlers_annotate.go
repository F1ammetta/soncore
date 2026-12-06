package opensubsonic

import (
	"net/http"
	"time"

	"soncore/internal/auth"
	"soncore/internal/db"
)

func (h *Handler) star(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.setStar(w, r, p, q, true)
}

func (h *Handler) unstar(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.setStar(w, r, p, q, false)
}

func (h *Handler) setStar(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params, starred bool) {
	targets := []struct {
		kind string
		ids  []string
	}{
		{"track", q.list("id")},
		{"album", q.list("albumId")},
		{"artist", q.list("artistId")},
	}
	total := 0
	for _, t := range targets {
		total += len(t.ids)
	}
	if total > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many ids in one request", h.Cfg.DefaultFormat)
		return
	}
	touched := false
	for _, t := range targets {
		for _, id := range t.ids {
			if err := h.DB.SetStar(r.Context(), p.User.ID, t.kind, id, starred); err != nil {
				h.fail(w, r, err)
				return
			}
			touched = true
		}
	}
	if !touched {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id, albumId or artistId", h.Cfg.DefaultFormat)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) setRating(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.SetRating(r.Context(), p.User.ID, id, q.int("rating", 0)); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) scrobble(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	ids := q.list("id")
	if len(ids) == 0 {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if len(ids) > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many ids in one request", h.Cfg.DefaultFormat)
		return
	}
	submission := q.bool("submission", true)
	session := q.str("c", "")

	for _, id := range ids {
		if submission {
			counted, err := h.DB.RecordScrobbleCounted(r.Context(), db.NewID("e"), p.User.ID, id, session, 0, true)
			if err != nil {
				h.fail(w, r, err)
				return
			}
			if counted {
				h.forwardScrobble(r.Context(), p.User.ID, id, 0)
			}
			continue
		}
		if err := h.DB.SetNowPlaying(r.Context(), p.User.ID, id, session, 0); err != nil {
			h.fail(w, r, err)
			return
		}
		h.forwardNowPlaying(r.Context(), p.User.ID, id)
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

// reportPlayback implements the OpenSubsonic playbackReport extension.
func (h *Handler) reportPlayback(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("mediaId", q.str("id", ""))
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: mediaId", h.Cfg.DefaultFormat)
		return
	}
	positionMS := q.int64("positionMs", 0)
	state := q.str("state", "playing")
	// The report cadence is the only server-side view into a client's player
	// state; it is how a "nothing plays" report gets diagnosed.
	h.Log.Debug("playback report", "media", id, "state", state,
		"position_ms", positionMS, "rate", q.str("playbackRate", ""),
		"client", q.str("c", ""))

	if state == "stopped" {
		counted, err := h.DB.RecordScrobbleCounted(r.Context(), db.NewID("e"), p.User.ID, id,
			q.str("c", ""), positionMS, true)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if counted {
			h.forwardScrobble(r.Context(), p.User.ID, id, positionMS)
		}
	} else {
		if err := h.DB.SetNowPlaying(r.Context(), p.User.ID, id, q.str("c", ""), positionMS); err != nil {
			h.fail(w, r, err)
			return
		}
		h.forwardNowPlaying(r.Context(), p.User.ID, id)
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) getNowPlaying(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	// Only report activity from the last 5 minutes, like Navidrome.
	entries, err := h.DB.ListNowPlaying(r.Context(), time.Now().Unix()-300)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	for i := range entries {
		tracks := []db.Track{entries[i].Track}
		h.annotateTracks(r.Context(), p.User.ID, tracks)
		entries[i].Track = tracks[0]
	}
	out := &NowPlaying{}
	for _, e := range entries {
		out.Entries = append(out.Entries, NowPlayingEntry{
			Child:      toChild(e.Track),
			Username:   e.Username,
			MinutesAgo: e.MinutesAgo,
			PlayerName: e.PlayerName,
		})
	}
	env := NewEnvelope()
	env.NowPlaying = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getPlayQueue(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	tracks, current, position, err := h.DB.GetPlayQueue(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changedAt, err := h.DB.PlayQueueChangedAt(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &PlayQueue{
		Username:  p.User.Username,
		ChangedBy: p.User.Username,
		Changed:   ISO(changedAt),
		Position:  position,
		Entries:   make([]Child, 0, len(tracks)),
	}
	for _, t := range tracks {
		out.Entries = append(out.Entries, toChild(t))
	}
	if current >= 0 && current < len(tracks) {
		out.Current = tracks[current].ID
	}
	env := NewEnvelope()
	env.PlayQueue = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getPlayQueueByIndex is the indexBasedQueue variant: same entries, plus the
// cursor index the client saved.
func (h *Handler) getPlayQueueByIndex(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	tracks, current, position, err := h.DB.GetPlayQueue(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changedAt, err := h.DB.PlayQueueChangedAt(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	idx := current
	out := &PlayQueue{
		Username:     p.User.Username,
		ChangedBy:    p.User.Username,
		Changed:      ISO(changedAt),
		Position:     position,
		CurrentIndex: &idx,
		Entries:      make([]Child, 0, len(tracks)),
	}
	for _, t := range tracks {
		out.Entries = append(out.Entries, toChild(t))
	}
	if current >= 0 && current < len(tracks) {
		out.Current = tracks[current].ID
	}
	env := NewEnvelope()
	env.PlayQueue = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) savePlayQueue(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	ids := q.list("id")
	if len(ids) == 0 {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if len(ids) > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many ids in one request", h.Cfg.DefaultFormat)
		return
	}
	currentIndex := 0
	if current := q.str("current", ""); current != "" {
		for i, id := range ids {
			if id == current {
				currentIndex = i
				break
			}
		}
	} else {
		currentIndex = q.int("currentIndex", 0)
	}
	if currentIndex < 0 || currentIndex >= len(ids) {
		currentIndex = 0
	}
	if err := h.DB.SavePlayQueue(r.Context(), p.User.ID, ids, currentIndex, q.int64("position", 0)); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

// savePlayQueueByIndex implements the indexBasedQueue contract: an empty id
// list clears the queue, and an out-of-range currentIndex is error code 10
// rather than a silent reset to the first track.
func (h *Handler) savePlayQueueByIndex(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	ids := q.list("id")
	if len(ids) == 0 {
		if err := h.DB.ClearPlayQueue(r.Context(), p.User.ID); err != nil {
			h.fail(w, r, err)
			return
		}
		Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
		return
	}
	if len(ids) > maxListIDs {
		WriteError(w, r, ErrGeneric, "Too many ids in one request", h.Cfg.DefaultFormat)
		return
	}
	currentIndex := q.int("currentIndex", 0)
	if currentIndex < 0 || currentIndex >= len(ids) {
		WriteError(w, r, ErrMissingParameter,
			"currentIndex is out of range", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.SavePlayQueue(r.Context(), p.User.ID, ids, currentIndex, q.int64("position", 0)); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}
