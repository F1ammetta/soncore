package opensubsonic

import (
	"errors"
	"net/http"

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
