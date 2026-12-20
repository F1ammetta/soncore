package opensubsonic

import (
	"errors"
	"net/http"
	"strings"

	"soncore/internal/auth"
	"soncore/internal/db"
)

const defaultIgnoredArticles = "The El La Los Las Le Les"

func (h *Handler) getArtists(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	artists, err := h.DB.ListArtists(r.Context(), false)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateArtists(r.Context(), p.User.ID, artists)
	env := NewEnvelope()
	env.Artists = &Artists{
		IgnoredArticles: defaultIgnoredArticles,
		Index:           emptyIndexes(groupIndexes(artists, defaultIgnoredArticles)),
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getIndexes(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	artists, err := h.DB.ListArtists(r.Context(), false)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateArtists(r.Context(), p.User.ID, artists)
	env := NewEnvelope()
	env.Indexes = &Indexes{
		IgnoredArticles: defaultIgnoredArticles,
		LastModified:    h.DB.LastModified(r.Context()),
		Index:           emptyIndexes(groupIndexes(artists, defaultIgnoredArticles)),
		Child:           []Child{},
		Shortcut:        []Shortcut{},
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getArtist(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	artist, err := h.DB.GetArtist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	albums, err := h.DB.ListAlbumsByArtist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateArtist(r.Context(), p.User.ID, artist)
	h.annotateAlbums(r.Context(), p.User.ID, albums)
	wire := toArtist(*artist)
	for _, a := range albums {
		wire.Album = append(wire.Album, toAlbum(a))
	}
	env := NewEnvelope()
	env.Artist = &wire
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getAlbum(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "")
	if id == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: id", h.Cfg.DefaultFormat)
		return
	}
	album, err := h.DB.GetAlbum(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tracks, err := h.DB.ListTracksByAlbum(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateAlbum(r.Context(), p.User.ID, album)
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &AlbumWithSongs{AlbumID3: toAlbum(*album), Songs: make([]Child, 0, len(tracks))}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	env.Album = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getSong(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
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
	tracks := []db.Track{*track}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	child := toChild(tracks[0])
	env := NewEnvelope()
	env.Song = &child
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getMusicDirectory(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	id := q.str("id", "1")

	// Root: list artists as folders.
	if id == "" || id == "1" {
		artists, err := h.DB.ListArtists(r.Context(), false)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.annotateArtists(r.Context(), p.User.ID, artists)
		dir := &Directory{ID: "1", Name: "Music", Title: "Music", IsDir: true}
		for _, a := range artists {
			dir.Children = append(dir.Children, Child{
				ID:       a.ID,
				IsDir:    true,
				Title:    a.Name,
				Artist:   a.Name,
				CoverArt: coverArtID(a.CoverArt, a.ID),
				Starred:  ISOPtr(a.StarredAt),
			})
		}
		env := NewEnvelope()
		env.Directory = dir
		Write(w, r, env, h.Cfg.DefaultFormat)
		return
	}

	if album, err := h.DB.GetAlbum(r.Context(), id); err == nil {
		tracks, err := h.DB.ListTracksByAlbum(r.Context(), id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.annotateTracks(r.Context(), p.User.ID, tracks)
		dir := &Directory{ID: album.ID, Name: album.Name, Title: album.Name, Parent: album.ArtistID, IsDir: true}
		for _, t := range tracks {
			dir.Children = append(dir.Children, toChild(t))
		}
		env := NewEnvelope()
		env.Directory = dir
		Write(w, r, env, h.Cfg.DefaultFormat)
		return
	} else if !errors.Is(err, db.ErrNotFound) {
		h.fail(w, r, err)
		return
	}

	artist, err := h.DB.GetArtist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	albums, err := h.DB.ListAlbumsByArtist(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateArtist(r.Context(), p.User.ID, artist)
	h.annotateAlbums(r.Context(), p.User.ID, albums)
	dir := &Directory{ID: artist.ID, Name: artist.Name, Title: artist.Name, Parent: "1", IsDir: true}
	for _, a := range albums {
		dir.Children = append(dir.Children, Child{
			ID:       a.ID,
			Parent:   artist.ID,
			IsDir:    true,
			Title:    a.Name,
			Album:    a.Name,
			Artist:   a.ArtistName,
			Year:     a.Year,
			Genre:    a.Genre,
			CoverArt: coverArtID(a.CoverArt, a.ID),
			Starred:  ISOPtr(a.StarredAt),
		})
	}
	env := NewEnvelope()
	env.Directory = dir
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getGenres(w http.ResponseWriter, r *http.Request, _ *auth.Principal, _ params) {
	genres, err := h.DB.Genres(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := &Genres{}
	for _, g := range genres {
		out.Genres = append(out.Genres, Genre{Name: g.Name, SongCount: g.SongCount, AlbumCount: g.AlbumCount})
	}
	env := NewEnvelope()
	env.Genres = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getAlbumList(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.albumList(w, r, p, q, false)
}

func (h *Handler) getAlbumList2(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.albumList(w, r, p, q, true)
}

func (h *Handler) albumList(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params, modern bool) {
	kind := db.AlbumListType(q.str("type", "newest"))
	albums, err := h.DB.ListAlbums(r.Context(), kind,
		clampLimit(q.int("size", 50), 500), q.int("offset", 0), q.int("fromYear", 0), q.int("toYear", 0), q.str("genre", ""), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateAlbums(r.Context(), p.User.ID, albums)
	list := &AlbumList{Albums: make([]AlbumID3, 0, len(albums))}
	for _, a := range albums {
		list.Albums = append(list.Albums, toAlbum(a))
	}
	env := NewEnvelope()
	if modern {
		env.AlbumList2 = list
	} else {
		env.AlbumList = list
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) searchLegacy(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.search(w, r, p, q, searchLegacy)
}

func (h *Handler) search2(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.search(w, r, p, q, searchV2)
}

func (h *Handler) search3(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	h.search(w, r, p, q, searchV3)
}

// searchFlavour selects the envelope key: `search` predates `search2` and
// returns a searchResult element whose children are the same.
type searchFlavour int

const (
	searchLegacy searchFlavour = iota
	searchV2
	searchV3
)

// normalizeSearchQuery turns the "give me everything" sentinels into an empty
// query. Symfonium enumerates the library with `query=""` — two literal quote
// characters — and a server that searches for that string returns nothing, so
// the client concludes the library is empty (0 tracks).
func normalizeSearchQuery(raw string) string {
	q := strings.TrimSpace(raw)
	if len(q) >= 2 {
		if (q[0] == '"' && q[len(q)-1] == '"') || (q[0] == '\'' && q[len(q)-1] == '\'') {
			q = strings.TrimSpace(q[1 : len(q)-1])
		}
	}
	if q == "*" {
		return ""
	}
	return q
}

// maxSearchCount is the server cap for one search3 page. Feishin pages the
// Tracks, Albums and Artists views in blocks of 500 and stops as soon as a page
// is shorter than 500, so a lower cap is read as end of library: clamping to
// 200 made Feishin show only the first 200 tracks.
const maxSearchCount = 500

func (h *Handler) search(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params, flavour searchFlavour) {
	query := normalizeSearchQuery(q.str("query", ""))
	result, err := h.DB.Search3(r.Context(), query,
		clampLimit(q.int("artistCount", 20), maxSearchCount), q.int("artistOffset", 0),
		clampLimit(q.int("albumCount", 20), maxSearchCount), q.int("albumOffset", 0),
		clampLimit(q.int("songCount", 20), maxSearchCount), q.int("songOffset", 0))
	if err != nil {
		h.fail(w, r, err)
		return
	}

	h.annotateArtists(r.Context(), p.User.ID, result.Artists)
	h.annotateAlbums(r.Context(), p.User.ID, result.Albums)
	h.annotateTracks(r.Context(), p.User.ID, result.Tracks)
	out := &SearchResult{}
	for _, a := range result.Artists {
		out.Artists = append(out.Artists, toArtist(a))
	}
	for _, a := range result.Albums {
		out.Albums = append(out.Albums, toAlbum(a))
	}
	for _, t := range result.Tracks {
		out.Songs = append(out.Songs, toChild(t))
	}

	env := NewEnvelope()
	switch flavour {
	case searchV3:
		env.SearchResult3 = out
	case searchV2:
		env.SearchResult2 = out
	default:
		env.SearchResult = out
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getStarred(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	h.starred(w, r, p, false)
}

func (h *Handler) getStarred2(w http.ResponseWriter, r *http.Request, p *auth.Principal, _ params) {
	h.starred(w, r, p, true)
}

func (h *Handler) starred(w http.ResponseWriter, r *http.Request, p *auth.Principal, modern bool) {
	artists, albums, tracks, err := h.DB.Starred(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateAlbums(r.Context(), p.User.ID, albums)
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &Starred{
		Artists: make([]ArtistID3, 0, len(artists)),
		Albums:  make([]AlbumID3, 0, len(albums)),
		Songs:   make([]Child, 0, len(tracks)),
	}
	for _, a := range artists {
		out.Artists = append(out.Artists, toArtist(a))
	}
	for _, a := range albums {
		out.Albums = append(out.Albums, toAlbum(a))
	}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	if modern {
		env.Starred2 = out
	} else {
		env.Starred = out
	}
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getRandomSongs(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	tracks, err := h.DB.RandomTracks(r.Context(), clampLimit(q.int("size", 10), 500),
		q.str("genre", ""), q.int("fromYear", 0), q.int("toYear", 0))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &Songs{Songs: make([]Child, 0, len(tracks))}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	env.RandomSongs = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getSongsByGenre(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	tracks, err := h.DB.TracksByGenre(r.Context(), q.str("genre", ""),
		clampLimit(q.int("count", 50), 500), q.int("offset", 0))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &Songs{Songs: make([]Child, 0, len(tracks))}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	env.SongsByGenre = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

func (h *Handler) getTopSongs(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	artist := q.str("artist", "")
	if artist == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: artist", h.Cfg.DefaultFormat)
		return
	}
	tracks, err := h.DB.TopSongsByArtist(r.Context(), artist, clampLimit(q.int("count", 50), 500), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.annotateTracks(r.Context(), p.User.ID, tracks)
	out := &Songs{Songs: make([]Child, 0, len(tracks))}
	for _, t := range tracks {
		out.Songs = append(out.Songs, toChild(t))
	}
	env := NewEnvelope()
	env.TopSongs = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}
