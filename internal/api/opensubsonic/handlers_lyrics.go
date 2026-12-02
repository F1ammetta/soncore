package opensubsonic

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"soncore/internal/auth"
	"soncore/internal/lyrics"
)

func (h *Handler) getLyricsBySongId(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	track, err := h.DB.GetTrack(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	env := NewEnvelope()
	list := &LyricsList{}

	if h.Lyrics != nil {
		res, err := h.Lyrics.Get(r.Context(), track)
		if err != nil && !errors.Is(err, lyrics.ErrNotFound) {
			h.Log.Debug("lyrics lookup", "track", track.ID, "err", err)
		}
		if res != nil {
			// `lang` is required by the spec; when the source does not say
			// which language the lines are, ISO 639-2 "und" is the honest
			// answer and keeps strict clients happy.
			lang := res.Language
			if lang == "" {
				lang = "und"
			}
			doc := StructuredLyrics{
				DisplayArtist: track.ArtistName,
				DisplayTitle:  track.Title,
				Synced:        res.Synced,
				Lang:          lang,
				Offset:        res.OffsetMS,
			}
			for _, l := range res.Lines {
				doc.Lines = append(doc.Lines, Line{Start: l.StartMS, Value: l.Text})
			}
			list.StructuredLyrics = append(list.StructuredLyrics, doc)
		}
	}

	env.LyricsList = list
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getLyrics is the legacy endpoint: it looks up the best matching track by
// artist/title and returns its plain text.
func (h *Handler) getLyrics(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	artist := q.str("artist", "")
	title := q.str("title", "")
	env := NewEnvelope()
	out := &Lyrics{Artist: artist, Title: title}

	if title != "" {
		if track, err := h.DB.FindTrackByTitleArtist(r.Context(), title, artist); err == nil && h.Lyrics != nil {
			if res, lerr := h.Lyrics.Get(r.Context(), track); lerr == nil {
				out.Value = res.Plain
				if out.Value == "" && len(res.Lines) > 0 {
					out.Value = res.Lines[0].Text
				}
			}
		}
	}
	env.Lyrics = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// apiLyrics is the first-party lyrics surface: the full document with its
// source, whether it is synced, the file's own offset and every line including
// a 0 ms one. `POST /api/tracks/{id}/lyrics/refresh` drops the cache first.
func (h *Handler) apiLyrics(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	track, err := h.DB.GetTrack(ctx, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "track not found"})
		return
	}

	out := map[string]any{"found": false, "synced": false, "offsetMs": 0, "lines": []any{}}
	if h.Lyrics == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}

	var res *lyrics.Result
	if r.Method == http.MethodPost {
		res, err = h.Lyrics.Refresh(ctx, track)
	} else {
		res, err = h.Lyrics.Get(ctx, track)
	}
	if err != nil {
		if !errors.Is(err, lyrics.ErrNotFound) {
			// A provider failure is reported as "not found" today; the retry
			// action is the client's escape hatch either way.
			h.Log.Debug("lyrics lookup", "track", track.ID, "err", err)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}

	lines := make([]map[string]any, 0, len(res.Lines))
	for _, line := range res.Lines {
		lines = append(lines, map[string]any{"start": line.StartMS, "value": line.Text})
	}
	out = map[string]any{
		"found":    true,
		"source":   res.Source,
		"synced":   res.Synced && len(lines) > 0,
		"lang":     strings.TrimSpace(res.Language),
		"offsetMs": res.OffsetMS,
		"lines":    lines,
		"plain":    res.Plain,
	}
	writeJSON(w, http.StatusOK, out)
}
