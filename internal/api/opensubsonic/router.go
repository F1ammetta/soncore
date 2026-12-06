package opensubsonic

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"soncore/internal/artwork"
	"soncore/internal/auth"
	"soncore/internal/config"
	"soncore/internal/db"
	"soncore/internal/lyrics"
	"soncore/internal/scrobble"
	"soncore/internal/webui"
)

// Handler serves every /rest/* endpoint.
type Handler struct {
	DB      *db.DB
	Cfg     *config.Config
	Auth    *auth.Authenticator
	Art     *artwork.Cache
	Lyrics  *lyrics.Service
	Log     *slog.Logger
	Trigger func() // asks the scanner to start a background scan
	// Reanalyze queues a single track for re-analysis. Nil means the feature
	// is unavailable (e.g. a stub build).
	Reanalyze func(trackID, path string)
	// EmbedText embeds a prompt for semantic search. Nil disables that layer.
	EmbedText func(ctx context.Context, prompt string) ([]float32, error)
	// Scrobbler forwards plays to Last.fm when configured. Nil means the
	// feature is off (no API credentials).
	Scrobbler *scrobble.Service

	routes map[string]endpoint

	// Last.fm enrichment for getArtistInfo2/getAlbumInfo2. Guarded by infoMu;
	// the maps are created on first use so a zero Handler still works.
	infoMu    sync.Mutex
	infoCache map[string]infoEntry
	infoWarn  sync.Once

	// Acoustic map projection cache (see api_explore.go).
	exploreMu    sync.Mutex
	exploreBuild sync.Mutex
	exploreCache map[string]exploreEntry

	// Web login rate limit + Argon2 concurrency cap (see login_limiter.go).
	loginOnce sync.Once
	login     *loginLimiter

	// Bounds concurrent ffmpeg transcodes (see handlers_media.go).
	transcodeOnce sync.Once
	transcodes    chan struct{}

	// bg tracks background refreshers so shutdown can wait for them before
	// closing the DB or ONNX sessions.
	bg sync.WaitGroup

	// recommendMu serialises recommendation generation: the scheduler, a new
	// account bootstrap and /api/recommendations/refresh must not write the
	// same playlist concurrently.
	recommendMu sync.Mutex
}

// WaitBackground blocks until the refreshers started by this handler have
// exited. Call it after cancelling the server context.
func (h *Handler) WaitBackground() { h.bg.Wait() }

func (h *Handler) acquireTranscode() bool {
	h.transcodeOnce.Do(func() { h.transcodes = make(chan struct{}, 2) })
	select {
	case h.transcodes <- struct{}{}:
		return true
	default:
		return false
	}
}

func (h *Handler) releaseTranscode() { <-h.transcodes }

func (h *Handler) loginLimits() *loginLimiter {
	h.loginOnce.Do(func() {
		h.login = newLoginLimiter(5, 15*time.Minute, 2)
	})
	return h.login
}

type endpoint func(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params)

// New builds the handler and its route table.
func New(database *db.DB, cfg *config.Config, authenticator *auth.Authenticator, art *artwork.Cache, log *slog.Logger) *Handler {
	lyricService := lyrics.NewService(
		database,
		log,
		&http.Client{Timeout: cfg.LyricsTimeout},
		lyrics.ProvidersFromNames(cfg.LyricsProviders),
		cfg.LyricsNegativeTTL,
	)
	h := &Handler{DB: database, Cfg: cfg, Auth: authenticator, Art: art, Lyrics: lyricService, Log: log}
	h.routes = map[string]endpoint{
		// System
		"ping":                      h.ping,
		"getLicense":                h.getLicense,
		"getUser":                   h.getUser,
		"getUsers":                  h.getUsers,
		"createUser":                h.createUser,
		"updateUser":                h.updateUser,
		"deleteUser":                h.deleteUser,
		"changePassword":            h.changePassword,
		"getChatMessages":           h.getChatMessages,
		"addChatMessage":            h.addChatMessage,
		"tokenInfo":                 h.tokenInfo,
		"getOpenSubsonicExtensions": h.getOpenSubsonicExtensions,
		"getMusicFolders":           h.getMusicFolders,
		"getScanStatus":             h.getScanStatus,
		"startScan":                 h.startScan,
		// Browsing
		"getIndexes":        h.getIndexes,
		"getMusicDirectory": h.getMusicDirectory,
		"getArtists":        h.getArtists,
		"getArtist":         h.getArtist,
		"getAlbum":          h.getAlbum,
		"getSong":           h.getSong,
		"getArtistInfo":     h.getArtistInfo,
		"getArtistInfo2":    h.getArtistInfo2,
		"getAlbumInfo":      h.getAlbumInfo,
		"getAlbumInfo2":     h.getAlbumInfo2,
		"getGenres":         h.getGenres,
		"getAlbumList":      h.getAlbumList,
		"getAlbumList2":     h.getAlbumList2,
		"search":            h.searchLegacy,
		"search2":           h.search2,
		"search3":           h.search3,
		// Media
		"stream":               h.stream,
		"download":             h.download,
		"getCoverArt":          h.getCoverArt,
		"getAvatar":            h.getAvatar,
		"getTranscodeDecision": h.transcodeDecision,
		"getTranscodeStream":   h.transcodeStream,
		// Similarity
		"getSimilarSongs":       h.getSimilarSongs,
		"getSimilarSongs2":      h.getSimilarSongs2,
		"getSonicSimilarTracks": h.getSonicSimilarTracks,
		"findSonicPath":         h.findSonicPath,
		// Annotations & telemetry
		"star":                       h.star,
		"unstar":                     h.unstar,
		"setRating":                  h.setRating,
		"scrobble":                   h.scrobble,
		"reportPlayback":             h.reportPlayback,
		"getStarred":                 h.getStarred,
		"getStarred2":                h.getStarred2,
		"getRandomSongs":             h.getRandomSongs,
		"getSongsByGenre":            h.getSongsByGenre,
		"getTopSongs":                h.getTopSongs,
		"getNowPlaying":              h.getNowPlaying,
		"getPlayQueue":               h.getPlayQueue,
		"savePlayQueue":              h.savePlayQueue,
		"getBookmarks":               h.getBookmarks,
		"createBookmark":             h.createBookmark,
		"deleteBookmark":             h.deleteBookmark,
		"jukeboxControl":             h.jukeboxControl,
		"getInternetRadioStations":   h.getInternetRadioStations,
		"createInternetRadioStation": h.createInternetRadioStation,
		"updateInternetRadioStation": h.updateInternetRadioStation,
		"deleteInternetRadioStation": h.deleteInternetRadioStation,
		"getShares":                  h.getShares,
		"createShare":                h.unsupported("Sharing"),
		"updateShare":                h.unsupported("Sharing"),
		"deleteShare":                h.unsupported("Sharing"),
		"getPodcasts":                h.getPodcasts,
		"getNewestPodcasts":          h.getNewestPodcasts,
		"refreshPodcasts":            h.unsupported("Podcasts"),
		"createPodcastChannel":       h.unsupported("Podcasts"),
		"deletePodcastChannel":       h.unsupported("Podcasts"),
		"deletePodcastEpisode":       h.unsupported("Podcasts"),
		"downloadPodcastEpisode":     h.unsupported("Podcasts"),
		"getVideos":                  h.getVideos,
		"getVideoInfo":               h.unsupported("Video"),
		"getCaptions":                h.unsupported("Video captions"),
		"hls":                        h.unsupported("HLS streaming"),
		"getPlayQueueByIndex":        h.getPlayQueueByIndex,
		"savePlayQueueByIndex":       h.savePlayQueueByIndex,
		// Playlists
		"getPlaylists":   h.getPlaylists,
		"getPlaylist":    h.getPlaylist,
		"createPlaylist": h.createPlaylist,
		"updatePlaylist": h.updatePlaylist,
		"deletePlaylist": h.deletePlaylist,
		// Lyrics: tags and sidecars, then the provider waterfall.
		"getLyrics":         h.getLyrics,
		"getLyricsBySongId": h.getLyricsBySongId,
	}
	return h
}

// Routes mounts /rest, the Web UI API, and the embedded SPA.
//
// Order matters: /rest, /api and /healthz are registered before the SPA
// fallback, which answers every unmatched GET with index.html.
func (h *Handler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(h.recoverer)
	if h.Cfg.TrustProxy {
		r.Use(middleware.RealIP)
	}
	r.Use(h.logMiddleware)

	r.HandleFunc("/rest/{method}", h.dispatch)
	r.HandleFunc("/rest", h.dispatch)
	r.Get("/healthz", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		// Liveness by default; ?ready=1 also checks that SQLite answers, so a
		// wedged or deleted database is not reported healthy.
		if req.URL.Query().Get("ready") == "1" {
			ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
			defer cancel()
			if err := h.DB.PingContext(ctx); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("database unavailable\n"))
				return
			}
		}
		_, _ = w.Write([]byte("ok\n"))
	})

	r.Route("/api", func(ar chi.Router) {
		// Session endpoints (unauthenticated by definition).
		ar.Post("/login", h.webLogin)
		ar.Post("/logout", h.webLogout)

		// Last.fm redirects the browser here without our SameSite=Strict
		// cookie; the token in the URL identifies the user.
		ar.Get("/scrobblers/lastfm/callback", h.apiScrobblerCallback)

		// Everything below requires a session cookie.
		ar.Group(func(pr chi.Router) {
			pr.Use(h.requireSession)
			pr.Get("/me", h.webMe)

			pr.Get("/library/tracks", h.apiLibraryTracks)
			pr.Get("/library/albums", h.apiLibraryAlbums)
			pr.Get("/library/artists", h.apiLibraryArtists)
			pr.Get("/tracks/{id}", h.apiTrack)
			pr.Get("/tracks/{id}/analysis", h.apiTrackAnalysis)
			pr.Post("/tracks/{id}/reanalyze", h.apiReanalyze)
			pr.Get("/tracks/{id}/lyrics", h.apiLyrics)
			pr.Post("/tracks/{id}/lyrics/refresh", h.apiLyrics)

			pr.Get("/mixes", h.apiListMixes)
			pr.Post("/mixes", h.apiCreateMix)
			pr.Get("/mixes/{id}", h.apiGetMix)
			pr.Patch("/mixes/{id}", h.apiUpdateMix)
			pr.Delete("/mixes/{id}", h.apiDeleteMix)

			pr.Post("/mixes/{id}/publish", h.apiPublishMix)
			pr.Delete("/mixes/{id}/publish", h.apiUnpublishMix)
			pr.Post("/mixes/{id}/refresh", h.apiRefreshMix)

			pr.Put("/playlists/{id}/cover", h.apiPlaylistCover)
			pr.Delete("/playlists/{id}/cover", h.apiPlaylistCover)

			pr.Post("/vibe/query", h.apiVibeQuery)
			// Account management (admin-only, enforced per handler so every
			// route in handlers_users.go is covered).
			pr.Get("/users", h.apiListUsers)
			pr.Post("/users", h.apiCreateUser)
			pr.Patch("/users/{id}", h.apiUpdateUser)
			pr.Delete("/users/{id}", h.apiDeleteUser)

			pr.Get("/scrobblers", h.apiScrobblerStatus)
			pr.Post("/scrobblers/lastfm/connect", h.apiScrobblerConnect)
			pr.Post("/scrobblers/lastfm/complete", h.apiScrobblerComplete)
			pr.Delete("/scrobblers/lastfm", h.apiScrobblerDisconnect)

			pr.Get("/scan", h.apiScan)
			pr.Post("/scan", h.apiScan)

			pr.Get("/explore", h.apiExplore)
			pr.Get("/explore/neighbours", h.apiExploreNeighbours)

			pr.Get("/stats", h.apiStats)
			pr.Get("/history", h.apiHistory)
			pr.Get("/recommendations", h.apiListRecommendations)
			pr.Post("/recommendations/refresh", h.apiRefreshRecommendations)
		})
	})

	// Backwards-compatible aliases for the original Web UI paths.
	r.Route("/api/webui", func(wr chi.Router) {
		wr.Post("/login", h.webLogin)
		wr.Post("/logout", h.webLogout)
		wr.Get("/me", h.webMe)
	})

	// The SPA must be mounted last so it never shadows an API route.
	if spa, err := webui.Handler(); err == nil {
		r.Handle("/*", spa)
	}

	return r
}

// requireSession validates the Web UI session cookie.
//
// Mutating requests must send `Content-Type: application/json`: a form-encoded
// cross-site POST cannot be sent without a CORS preflight, which this server
// never grants.
func (h *Handler) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not signed in"})
			return
		}
		claims, err := auth.ParseJWT(h.Cfg.SecretKey, cookie.Value)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "session expired"})
			return
		}

		// A session token outlives logout, a password reset and disabling the
		// account (TTL is measured in weeks). Re-check the account so admin
		// actions take effect immediately, and trust the DB for the admin bit
		// rather than a stale claim.
		user, err := h.DB.GetUserByID(r.Context(), claims.Sub)
		if err != nil || !user.Enabled || user.SessionVersion != claims.Ver {
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookie,
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
				Secure:   requestIsSecure(r, h.Cfg.TrustProxy),
				MaxAge:   -1,
			})
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "account disabled"})
			return
		}
		claims.Admin = user.IsAdmin
		claims.Name = user.Username

		switch r.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut:
			// Image uploads (a playlist cover) are the one exception: a browser
			// cannot send image/* from a cross-site form or without a CORS
			// preflight, which is never granted, so the defence holds.
			ct := r.Header.Get("Content-Type")
			if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "image/") {
				writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected application/json"})
				return
			}
		case http.MethodDelete:
			// A DELETE with a body is a mutation like the others; one without a
			// body cannot be sent by a cross-site form at all.
			if r.ContentLength > 0 {
				if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
					writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected application/json"})
					return
				}
			}
		}

		ctx := auth.WithClaims(r.Context(), claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request) {
	method := chi.URLParam(r, "method")
	method = strings.TrimSuffix(method, ".view")
	if method == "" {
		method = "ping"
	}

	fn, ok := h.routes[method]
	if !ok {
		h.Log.Warn("unknown method", "method", method,
			"client", r.URL.Query().Get("c"), "ip", clientIP(r, h.Cfg.TrustProxy))
		WriteError(w, r, ErrNotFound, "unknown method: "+method, h.Cfg.DefaultFormat)
		return
	}

	// The OpenSubsonic formPost extension: clients send the same parameters in
	// an urlencoded body. Parse it once here so authentication, `f` and the
	// handlers all see one merged parameter set. A 1 MiB cap keeps a stray
	// upload from buffering memory.
	if r.Method == http.MethodPost {
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if ct != "" && !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			WriteError(w, r, ErrGeneric,
				"POST requires application/x-www-form-urlencoded", h.Cfg.DefaultFormat)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := r.ParseForm(); err != nil {
			WriteError(w, r, ErrGeneric, "Invalid form body", h.Cfg.DefaultFormat)
			return
		}
	}

	var principal *auth.Principal
	if method != "getOpenSubsonicExtensions" {
		p, err := h.Auth.Authenticate(r)
		if err != nil {
			// The first-party UI has no Subsonic password, only a session
			// cookie. Fall back to it when no Subsonic credentials were
			// supplied at all (never when they were supplied and rejected).
			if err == auth.ErrNoCredentials {
				if cp, ok := h.principalFromSession(r); ok {
					principal = cp
				}
			}
			if principal == nil {
				code := ErrWrongCredentials
				msg := "Wrong username or password"
				if err == auth.ErrNoCredentials {
					msg = "Required parameter is missing: authentication"
				}
				h.Log.Warn("auth failed", "method", method, "ip", clientIP(r, h.Cfg.TrustProxy), "err", err)
				WriteError(w, r, code, msg, h.Cfg.DefaultFormat)
				return
			}
		} else {
			principal = p
		}
	}

	fn(w, r, principal, newParams(r))
}

// principalFromSession resolves the Web UI session cookie into a Principal.
// Used for /rest endpoints the first-party UI calls directly (stream, coverArt,
// lyrics, scrobble) so it never needs the user's Subsonic password.
func (h *Handler) principalFromSession(r *http.Request) (*auth.Principal, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, false
	}
	claims, err := auth.ParseJWT(h.Cfg.SecretKey, cookie.Value)
	if err != nil {
		return nil, false
	}
	user, err := h.DB.FindUserByID(r.Context(), claims.Sub)
	if err != nil || !user.Enabled || user.SessionVersion != claims.Ver {
		return nil, false
	}
	return &auth.Principal{User: user, Method: auth.MethodSession}, true
}

// recoverer keeps a handler panic inside the protocol. A bare HTTP 500 on
// /rest makes clients report a protocol failure; the Subsonic envelope (HTTP
// 200 with error code 0) is what they understand.
func (h *Handler) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				h.Log.Error("handler panic", "path", r.URL.Path, "panic", rec,
					"stack", string(debug.Stack()))
				if strings.HasPrefix(r.URL.Path, "/rest") {
					WriteError(w, r, ErrGeneric, "Internal error", h.Cfg.DefaultFormat)
					return
				}
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		h.Log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration_ms", time.Since(start).Milliseconds(),
			"ip", clientIP(r, h.Cfg.TrustProxy),
		)
	})
}

// clientIP honours proxy headers only when explicitly trusted.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if i := strings.IndexByte(xff, ','); i > 0 {
				return strings.TrimSpace(xff[:i])
			}
			return strings.TrimSpace(xff)
		}
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return strings.TrimSpace(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
