package opensubsonic

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// This file covers the parts of the OpenSubsonic surface that are not the
// core library: jukebox, internet radio, bookmarks, sharing, podcasts and
// videos. Clients probe several of them during start-up (Feishin asks for the
// jukebox status), and an unknown method there aborts their initialisation.
// Features Soncore does not implement answer with an empty, valid payload or a
// clear protocol error rather than "code 70".

// --- Jukebox ---------------------------------------------------------------

// jukeboxControl answers the status probe and refuses to drive a queue:
// Soncore streams to the client, it does not play on the server.
func (h *Handler) jukeboxControl(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	switch q.str("action", "get") {
	case "get", "status":
		env := NewEnvelope()
		env.JukeboxStatus = &JukeboxStatus{Gain: 1, Playing: false, CurrentIndex: -1}
		Write(w, r, env, h.Cfg.DefaultFormat)
	default:
		WriteError(w, r, ErrGeneric,
			"The soncore server does not support server-side jukebox playback; stream to the client instead",
			h.Cfg.DefaultFormat)
	}
}

// --- Internet radio --------------------------------------------------------

func (h *Handler) getInternetRadioStations(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	stations, err := h.DB.ListRadioStations(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := &InternetRadioStations{Stations: make([]InternetRadioStation, 0, len(stations))}
	for _, st := range stations {
		out.Stations = append(out.Stations, toRadioStation(st))
	}
	env := NewEnvelope()
	env.InternetRadioStations = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) createInternetRadioStation(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	streamURL := q.str("streamUrl", "")
	if streamURL == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: streamUrl", h.Cfg.DefaultFormat)
		return
	}
	station := db.RadioStation{
		ID:          uuid.NewString(),
		UserID:      p.User.ID,
		Name:        q.str("name", ""),
		StreamURL:   streamURL,
		HomePageURL: q.str("homePageUrl", ""),
		CreatedAt:   time.Now().Unix(),
	}
	if station.Name == "" {
		stockName := streamURLHost(streamURL)
		if stockName == "" {
			WriteError(w, r, ErrMissingParameter, "Required parameter is missing: name", h.Cfg.DefaultFormat)
			return
		}
		station.Name = stockName
	}
	if err := h.DB.CreateRadioStation(r.Context(), station); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) updateInternetRadioStation(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	streamURL := q.str("streamUrl", "")
	if streamURL == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: streamUrl", h.Cfg.DefaultFormat)
		return
	}
	err := h.DB.UpdateRadioStation(r.Context(), db.RadioStation{
		ID:          id,
		UserID:      p.User.ID,
		Name:        q.str("name", ""),
		StreamURL:   streamURL,
		HomePageURL: q.str("homePageUrl", ""),
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) deleteInternetRadioStation(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.DeleteRadioStation(r.Context(), p.User.ID, id); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

// --- Bookmarks -------------------------------------------------------------

func (h *Handler) createBookmark(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	position := q.int64("position", 0)
	if position < 0 {
		position = 0
	}
	if err := h.DB.UpsertBookmark(r.Context(), p.User.ID, id, position,
		q.str("comment", ""), time.Now().Unix()); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) deleteBookmark(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	if err := h.DB.DeleteBookmark(r.Context(), p.User.ID, id); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

// --- Sharing ---------------------------------------------------------------

func (h *Handler) getShares(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	env.Shares = &Shares{Items: []Share{}}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) unsupported(name string) endpoint {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
		WriteError(w, r, ErrGeneric, name+" is not supported by this server", h.Cfg.DefaultFormat)
	}
}

// --- Podcasts --------------------------------------------------------------

func (h *Handler) getPodcasts(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	env.Podcasts = &Podcasts{Channels: []PodcastChannel{}}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getNewestPodcasts(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	env.NewestPodcasts = &NewestPodcasts{Episodes: []PodcastEpisode{}}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// --- Videos ----------------------------------------------------------------

func (h *Handler) getVideos(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	env.Videos = &Videos{}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func toRadioStation(st db.RadioStation) InternetRadioStation {
	return InternetRadioStation{
		ID:          st.ID,
		Name:        st.Name,
		StreamURL:   st.StreamURL,
		HomePageURL: st.HomePageURL,
	}
}

// streamURLHost names a station after its host when the client omits a name,
// which the Subsonic API technically requires.
func streamURLHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}
