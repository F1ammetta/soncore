package opensubsonic

import (
	"context"
	"errors"
	"net/http"

	"soncore/internal/auth"
	"soncore/internal/db"
)

func (h *Handler) ping(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) getLicense(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	env.License = &License{Valid: true, Email: "self-hosted@soncore.local"}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) tokenInfo(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	env := NewEnvelope()
	env.TokenInfo = &TokenInfo{Username: p.User.Username, Admin: p.User.IsAdmin}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getOpenSubsonicExtensions must be reachable without authentication.
func (h *Handler) getOpenSubsonicExtensions(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	env := NewEnvelope()
	// Advertise only what is implemented. apiKeyAuthentication was listed
	// without the createApiKey/getApiKeys/deleteApiKey endpoints, so a client
	// that trusted it could end up with no usable credentials.
	env.OpenSubsonicExtensions = []Extension{{Name: "transcodeOffset", Versions: []int{1}},
		{Name: "formPost", Versions: []int{1}},
		{Name: "songLyrics", Versions: []int{1}},
		{Name: "sonicSimilarity", Versions: []int{1}},
		{Name: "playbackReport", Versions: []int{1}},
		{Name: "indexBasedQueue", Versions: []int{1}},
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getMusicFolders(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	folders, err := h.DB.ListMusicFolders(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := &MusicFolders{}
	for _, f := range folders {
		out.Folders = append(out.Folders, MusicFolder{ID: f.ID, Name: f.Name})
	}
	if len(out.Folders) == 0 {
		out.Folders = append(out.Folders, MusicFolder{ID: 1, Name: "Music"})
	}
	env := NewEnvelope()
	env.MusicFolders = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getScanStatus(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	status, err := h.DB.ScanStatus(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	env := NewEnvelope()
	env.ScanStatus = scanStatusPayload(status)
	env.ScanStatus.FolderCount = h.musicFolderCount(r.Context())
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) startScan(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	if h.Trigger != nil {
		go h.Trigger()
	}
	h.getScanStatus(w, r, nil, params{})
}

// musicFolderCount is the number of library roots. Subsonic clients (Feishin
// validates it) expect the field on every scanStatus payload.
func (h *Handler) musicFolderCount(ctx context.Context) int {
	folders, err := h.DB.ListMusicFolders(ctx)
	if err != nil || len(folders) == 0 {
		return 1
	}
	return len(folders)
}

func scanStatusPayload(s *db.ScanStatus) *ScanStatus {
	out := &ScanStatus{
		Scanning: s.Scanning,
		Count:    s.Count,
		LastScan: ISOPtr(s.LastScan),
		Current:  s.Current,
		Error:    s.Error,
	}
	return out
}

// fail maps internal errors to Subsonic error envelopes.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	code := ErrGeneric
	msg := "Internal error"
	switch {
	case errors.Is(err, db.ErrNotFound):
		code, msg = ErrNotFound, "The requested item was not found"
	case errors.Is(err, context.DeadlineExceeded):
		code, msg = ErrGeneric, "Request timed out"
	default:
		h.Log.Error("handler error", "path", r.URL.Path, "err", err)
	}
	WriteError(w, r, code, msg, h.Cfg.DefaultFormat)
}
