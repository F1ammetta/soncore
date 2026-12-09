// Command soncore is a self-hosted OpenSubsonic music server.
//
// The Go control plane owns config, SQLite, auth, the library scanner, the
// OpenSubsonic and /api surfaces, and the embedded web app. The Rust DSP/ML
// compute plane is linked through cgo with the soncore_dsp build tag.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"soncore/internal/analyzer"
	"soncore/internal/api/opensubsonic"
	"soncore/internal/artwork"
	"soncore/internal/auth"
	"soncore/internal/config"
	"soncore/internal/db"
	"soncore/internal/dsp"
	"soncore/internal/scanner"
	"soncore/internal/scrobble"
)

// buildFeatures records which optional Rust capabilities are linked into this
// binary. It is set with -ldflags at build time so that switching between the
// plain DSP staticlib and the embedding-enabled one changes the Go build ID —
// otherwise `go build` happily reuses a cached link and silently ships a
// binary without ONNX Runtime.
var buildFeatures = "dsp"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	// Credentials, sealed passwords and the database are owner-only. Set the
	// umask before anything creates a file so sidecars and caches inherit it.
	oldMask := syscall.Umask(0o077)
	defer syscall.Umask(oldMask)

	// `soncore import …` is a maintenance command: it works on the database
	// file and exits, so it must not load the runtime config (which creates the
	// data directory) or start the server.
	if len(os.Args) > 1 && os.Args[1] == "import" {
		return runImport(context.Background(), os.Args[2:])
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer database.Close()
	// A previous process may have been killed mid-scan (systemd SIGKILL); do
	// not report a scan that no longer exists.
	if err := database.ResetScanRunning(ctx); err != nil {
		log.Warn("reset scan state", "err", err)
	}

	vault, err := auth.NewVault(cfg.SecretKey)
	if err != nil {
		return err
	}

	authenticator := &auth.Authenticator{
		DB:                  database,
		Vault:               vault,
		AllowInsecureLegacy: cfg.AllowInsecureLegacy,
		TrustProxy:          cfg.TrustProxy,
	}

	if err := bootstrapAdmin(ctx, database, cfg, vault, log); err != nil {
		return err
	}
	if err := database.EnsureMusicFolder(ctx, "Music", cfg.MusicDir); err != nil {
		return err
	}

	art, err := artwork.New(filepath.Join(cfg.CacheDir, "artwork"), cfg.FFmpegPath)
	if err != nil {
		return err
	}
	if cfg.OnlineArt {
		art.EnableOnline(&http.Client{Timeout: 10 * time.Second})
	}

	sc := scanner.New(database, cfg, log)
	an := analyzer.New(database, log, cfg.AnalyzeWorkers)
	sc.OnIndexed = an.Enqueue
	// The enqueue channel is lossy by design; after a scan, ask the analyzer
	// for a catch-up so dropped jobs do not wait for a restart.
	sc.OnScanDone = func(scanCtx context.Context) {
		go an.Trigger(scanCtx)
	}

	// Embeddings are optional: they need a CLAP model file and a binary built
	// with the Rust `embed` feature. Any failure degrades to acoustic vectors
	// rather than blocking startup.
	if cfg.EmbedModel != "" {
		switch {
		case !dsp.EmbeddingCompiled():
			log.Warn("SONCORE_EMBED_MODEL is set but this binary has no embedding support",
				"model", cfg.EmbedModel, "hint", "build with --features embed and -tags soncore_dsp")
		default:
			emb, err := dsp.NewEmbedder(cfg.EmbedModel)
			if err != nil {
				log.Warn("embedding model failed to load; continuing with acoustic similarity", "err", err)
			} else {
				an.Embedder = emb
				log.Info("embeddings enabled", "model", cfg.EmbedModel, "dim", dsp.EmbeddingDim)

				// Optional: a *separate* text tower handle, so prompt embedding
				// never queues behind background audio inference.
				if cfg.EmbedTextModel != "" {
					switch {
					case cfg.EmbedTokenizer == "":
						log.Warn("SONCORE_EMBED_TEXT_MODEL set but SONCORE_EMBED_TOKENIZER is not")
					default:
						textEmb, err := dsp.NewTextEmbedder(cfg.EmbedTextModel, cfg.EmbedTokenizer)
						if err != nil {
							log.Warn("text model failed to load; prompts fall back to metadata", "err", err)
						} else {
							an.TextEmbedder = textEmb
							log.Info("prompt embeddings enabled", "model", cfg.EmbedTextModel, "separate_session", true)
						}
					}
				}
			}
		}
	}

	handler := opensubsonic.New(database, cfg, authenticator, art, log)
	handler.Trigger = sc.Trigger
	handler.EmbedText = an.EmbedText
	if cfg.LastFMAPIKey != "" && cfg.LastFMAPISecret != "" {
		handler.Scrobbler = &scrobble.Service{
			DB:     database,
			Vault:  vault,
			Client: scrobble.NewClient(cfg.LastFMBaseURL, cfg.LastFMAPIKey, cfg.LastFMAPISecret),
			Log:    log,
		}
		handler.Scrobbler.Start(ctx)
		log.Info("last.fm scrobbling enabled")
	}
	handler.StartMixRefresher(ctx, 10*time.Minute)
	handler.StartRecommendationRefresher(ctx, 30*time.Minute)
	handler.Reanalyze = func(trackID, path string) {
		// Delete first so a forced re-analysis cannot be mistaken for a no-op,
		// then queue it; the worker recomputes features and the acoustic vector.
		if err := database.DeleteAudioFeatures(context.WithoutCancel(ctx), trackID); err != nil {
			log.Warn("reanalyze: clear features", "track", trackID, "err", err)
			return
		}
		an.Enqueue(trackID, path)
	}

	an.Start(ctx)
	if cfg.AnalyzeOnStart {
		go an.Trigger(ctx)
	}
	if an.Available() {
		log.Info("analysis enabled", "workers", cfg.AnalyzeWorkers, "dsp_version", dsp.Version())
	}
	sc.Start(ctx)

	srv := &http.Server{
		Addr:              cfg.BindAddr,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: audio streams are long-lived by design.
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("soncore listening",
			"addr", cfg.BindAddr,
			"music", cfg.MusicDir,
			"data", cfg.DataDir,
			"version", config.Version,
			"features", buildFeatures,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn("graceful shutdown", "err", err)
	}

	// Join background work before closing the DB or ONNX sessions: the mix and
	// recommendation refreshers may be inside a query, and the scrobble drain
	// still owns a DB write.
	handler.WaitBackground()
	handler.Scrobbler.Wait()

	// Let in-flight analyses finish and persist; workers also exit on ctx.
	an.Stop()
	return nil
}

// bootstrapAdmin creates the first user when the users table is empty. If no
// password was supplied, one is generated and logged exactly once.
func bootstrapAdmin(ctx context.Context, database *db.DB, cfg *config.Config, vault *auth.Vault, log *slog.Logger) error {
	n, err := database.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}

	password := cfg.AdminPassword
	generated := false
	if password == "" {
		password = randomPassword()
		generated = true
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	sealed, err := vault.Seal(password)
	if err != nil {
		return err
	}

	user := db.User{
		ID:           uuid.NewString(),
		Username:     cfg.AdminUser,
		PasswordEnc:  sealed,
		PasswordHash: hash,
		IsAdmin:      true,
		Enabled:      true,
	}
	if err := database.CreateUser(ctx, user); err != nil {
		return fmt.Errorf("create bootstrap admin: %w", err)
	}

	log.Info("created initial admin user", "username", cfg.AdminUser)
	if generated {
		log.Warn("generated admin password (change it after first login)", "password", password)
	}
	return nil
}

func randomPassword() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "changeme-" + uuid.NewString()
	}
	return strings.TrimRight(base64.RawURLEncoding.EncodeToString(b), "=")
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}
