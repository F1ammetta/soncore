package opensubsonic

import (
	"net/http"
	"strings"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// getUser validates a login and returns the account. Feishin, in particular,
// calls it right after ping; without it every login attempt looks failed.
func (h *Handler) getUser(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	username := q.str("username", p.User.Username)

	target := p.User
	if !strings.EqualFold(username, p.User.Username) {
		if !p.User.IsAdmin {
			WriteError(w, r, ErrNotAuthorized, "Not authorized to query another user", h.Cfg.DefaultFormat)
			return
		}
		u, err := h.DB.FindUserByUsername(r.Context(), username)
		if err != nil {
			if err == db.ErrNotFound {
				WriteError(w, r, ErrNotFound, "User not found", h.Cfg.DefaultFormat)
				return
			}
			h.fail(w, r, err)
			return
		}
		target = u
	}

	info := userInfo(target, h.folderIDs(r))
	env := NewEnvelope()
	env.User = &info
	Write(w, r, env, h.Cfg.DefaultFormat)
}

// getUsers lists accounts; admin only, like the Subsonic API.
func (h *Handler) getUsers(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	if !p.User.IsAdmin {
		WriteError(w, r, ErrNotAuthorized, "Admin role required", h.Cfg.DefaultFormat)
		return
	}
	accounts, err := h.DB.ListUsers(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	folders := h.folderIDs(r)
	out := &Users{Users: make([]UserInfo, 0, len(accounts))}
	for i := range accounts {
		out.Users = append(out.Users, userInfo(&accounts[i], folders))
	}
	env := NewEnvelope()
	env.Users = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) folderIDs(r *http.Request) []int {
	folders, err := h.DB.ListMusicFolders(r.Context())
	if err != nil || len(folders) == 0 {
		return []int{1}
	}
	ids := make([]int, 0, len(folders))
	for _, f := range folders {
		ids = append(ids, f.ID)
	}
	return ids
}

func userInfo(u *db.User, folders []int) UserInfo {
	return UserInfo{
		Username:          u.Username,
		ScrobblingEnabled: true,
		AdminRole:         u.IsAdmin,
		SettingsRole:      u.IsAdmin,
		DownloadRole:      true,
		PlaylistRole:      true,
		CoverArtRole:      true,
		CommentRole:       true,
		StreamRole:        true,
		Folder:            folders,
	}
}
