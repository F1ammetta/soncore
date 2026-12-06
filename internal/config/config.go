// Package config loads Soncore's runtime configuration from the environment.
//
// Everything is environment driven so the binary can be dropped into a
// systemd unit without a config file. Optional knobs live in
// `Config` with sane defaults tuned for a low-power (Intel N150) box.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Version is the server version reported to OpenSubsonic clients. It is a var
// so release builds can stamp the tag with -X.
var Version = "0.1.0"

const (
	// APIVersion is the OpenSubsonic / Subsonic API version we speak.
	APIVersion = "1.16.1"

	// ServerType is the short identifier reported in the response envelope.
	ServerType = "soncore"
)

// Config is the fully-resolved runtime configuration.
type Config struct {
	// BindAddr is the listen address. Default 127.0.0.1:4533: the process is
	// expected to sit behind NGINX, never exposed directly.
	BindAddr string

	// MusicDir is the root of the library that gets scanned.
	MusicDir string

	// DataDir holds the SQLite database, cover cache, and generated secret.
	DataDir string

	// DBPath is the SQLite database file.
	DBPath string

	// CacheDir holds derived artifacts (cover thumbnails, future embeddings).
	CacheDir string

	// SecretKey is the 32-byte master key used for AES-256-GCM sealing of
	// Subsonic passwords at rest.
	SecretKey []byte

	// TrustProxy enables X-Forwarded-* / X-Real-IP handling.
	TrustProxy bool

	// PublicURL is the external base URL (for example https://music.example).
	// It is used for Last.fm callbacks and other links that leave the server.
	// Empty derives the URL from the incoming request.
	PublicURL string

	// AllowInsecureLegacy permits the plaintext Subsonic `p=` parameter over
	// cleartext HTTP. Only enable for local debugging.
	AllowInsecureLegacy bool

	// DefaultFormat is the response format when `f` is absent: "json" or "xml".
	DefaultFormat string

	// ScanInterval is the periodic rescan interval. 0 disables the ticker
	// (an initial scan still runs unless ScanOnStart is false).
	ScanInterval time.Duration

	// ScanOnStart triggers a library scan at boot.
	ScanOnStart bool

	// ScanWorkers is the metadata parse concurrency. Defaults to NumCPU/2,
	// minimum 1, so streaming never stutters during a scan.
	ScanWorkers int

	// AllowMassDelete disables the destructive-scan guard. It exists only for
	// the deliberate case of emptying or replacing a library.
	AllowMassDelete bool

	// AnalyzeOnStart queues a backfill of unanalyzed tracks at boot.
	AnalyzeOnStart bool

	// AnalyzeWorkers is the DSP pool size. Deliberately tiny: analysis is
	// CPU-bound and must never starve streaming on a low-power box.
	AnalyzeWorkers int

	// EmbedModel is the path to a CLAP audio-tower ONNX file. Empty disables
	// embeddings; acoustic similarity vectors are still built.
	EmbedModel string

	// EmbedTextModel is the CLAP text tower, and EmbedTokenizer its HuggingFace
	// tokenizer.json. Both are optional; without them prompts fall back to
	// metadata-only retrieval.
	EmbedTextModel string
	EmbedTokenizer string

	// FFmpegPath / FFprobePath are used for transcoding and duration probing.
	FFmpegPath  string
	FFprobePath string

	// Bootstrap admin credentials, only used when the users table is empty.
	AdminUser     string
	AdminPassword string

	// LogLevel is one of debug|info|warn|error.
	LogLevel string

	// LyricsProviders is the external lyrics waterfall, in order. An empty
	// list (or "none") restricts lookups to embedded tags and .lrc sidecars.
	LyricsProviders []string

	// LyricsTimeout bounds a single provider call.
	LyricsTimeout time.Duration

	// LyricsNegativeTTL is how long a "no lyrics found" result is cached.
	LyricsNegativeTTL time.Duration

	// OnlineArt enables the external cover fallback for albums whose files
	// carry no art (embedded or folder). Results are cached on disk.
	OnlineArt bool

	// Last.fm scrobbling. Both key and secret are required; the base URL is
	// overridable for tests and for compatible servers.
	LastFMAPIKey    string
	LastFMAPISecret string
	LastFMBaseURL   string

	// SessionTTL is the lifetime of Web UI session cookies.
	SessionTTL time.Duration
}

// Load reads the environment, applies defaults, and returns a validated Config.
func Load() (*Config, error) {
	dataDir := env("SONCORE_DATA_DIR", "./data")
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}

	musicDir := env("SONCORE_MUSIC_DIR", "/srv/music")
	absMusic, err := filepath.Abs(musicDir)
	if err != nil {
		return nil, fmt.Errorf("resolve music dir: %w", err)
	}

	cfg := &Config{
		BindAddr:            env("SONCORE_BIND_ADDR", "127.0.0.1:4533"),
		MusicDir:            absMusic,
		DataDir:             absData,
		DBPath:              filepath.Join(absData, "soncore.db"),
		CacheDir:            filepath.Join(absData, "cache"),
		TrustProxy:          envBool("SONCORE_TRUST_PROXY", false),
		PublicURL:           strings.TrimRight(env("SONCORE_PUBLIC_URL", ""), "/"),
		AllowInsecureLegacy: envBool("SONCORE_ALLOW_INSECURE_LEGACY", false),
		DefaultFormat:       strings.ToLower(env("SONCORE_DEFAULT_FORMAT", "json")),
		ScanInterval:        envDuration("SONCORE_SCAN_INTERVAL", time.Minute),
		ScanOnStart:         envBool("SONCORE_SCAN_ON_START", true),
		AllowMassDelete:     envBool("SONCORE_ALLOW_MASS_DELETE", false),
		ScanWorkers:         envInt("SONCORE_SCAN_WORKERS", max(1, runtime.NumCPU()/2)),
		AnalyzeOnStart:      envBool("SONCORE_ANALYZE_ON_START", true),
		AnalyzeWorkers:      envInt("SONCORE_ANALYZE_WORKERS", 1),
		EmbedModel:          env("SONCORE_EMBED_MODEL", ""),
		EmbedTextModel:      env("SONCORE_EMBED_TEXT_MODEL", ""),
		EmbedTokenizer:      env("SONCORE_EMBED_TOKENIZER", ""),
		FFmpegPath:          env("SONCORE_FFMPEG", "ffmpeg"),
		FFprobePath:         env("SONCORE_FFPROBE", "ffprobe"),
		AdminUser:           env("SONCORE_ADMIN_USER", "admin"),
		AdminPassword:       os.Getenv("SONCORE_ADMIN_PASSWORD"),
		LogLevel:            strings.ToLower(env("SONCORE_LOG_LEVEL", "info")),
		LyricsProviders:     envList("SONCORE_LYRICS_PROVIDERS", []string{"lrclib", "netease", "qq"}),
		LyricsTimeout:       envDuration("SONCORE_LYRICS_TIMEOUT", 8*time.Second),
		LyricsNegativeTTL:   envDuration("SONCORE_LYRICS_NEGATIVE_TTL", 14*24*time.Hour),
		OnlineArt:           envBool("SONCORE_ONLINE_ART", true),
		LastFMAPIKey:        env("SONCORE_LASTFM_API_KEY", ""),
		LastFMAPISecret:     env("SONCORE_LASTFM_SECRET", ""),
		LastFMBaseURL:       env("SONCORE_LASTFM_BASE_URL", "https://ws.audioscrobbler.com/2.0/"),
		SessionTTL:          envDuration("SONCORE_SESSION_TTL", 30*24*time.Hour),
	}

	if cfg.DefaultFormat != "json" && cfg.DefaultFormat != "xml" {
		return nil, fmt.Errorf("SONCORE_DEFAULT_FORMAT must be json or xml, got %q", cfg.DefaultFormat)
	}
	if cfg.ScanWorkers < 1 {
		cfg.ScanWorkers = 1
	}
	if cfg.AnalyzeWorkers < 1 {
		cfg.AnalyzeWorkers = 1
	}

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	if err := os.MkdirAll(cfg.CacheDir, 0o750); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}

	key, err := resolveSecretKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	cfg.SecretKey = key

	return cfg, nil
}

// resolveSecretKey accepts SONCORE_SECRET_KEY as base64 (std or raw), hex, or
// a raw >=32 byte string. When unset it loads (or creates, mode 0600) a
// persistent key inside DataDir so a restart never invalidates sealed
// Subsonic passwords. Operators can rotate by supplying the env var.
func resolveSecretKey(dataDir string) ([]byte, error) {
	if raw := os.Getenv("SONCORE_SECRET_KEY"); raw != "" {
		key, err := decodeKey(raw)
		if err != nil {
			return nil, fmt.Errorf("SONCORE_SECRET_KEY: %w", err)
		}
		return key, nil
	}

	path := filepath.Join(dataDir, "secret.key")
	if b, err := os.ReadFile(path); err == nil {
		key, decErr := decodeKey(strings.TrimSpace(string(b)))
		if decErr != nil {
			return nil, fmt.Errorf("parse %s: %w", path, decErr)
		}
		return key, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate secret key: %w", err)
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		return nil, fmt.Errorf("persist secret key: %w", err)
	}
	return key, nil
}

func decodeKey(s string) ([]byte, error) {
	// Try hex first (64 chars for 32 bytes).
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	// A successful base64 decode is only an answer when it yields exactly 32
	// bytes. A raw 32+ character key such as "abcdefghijklmnopqrstuvwxyz123456"
	// is itself valid base64 (decoding to 24 bytes); returning that error would
	// make the raw-string fallback unreachable.
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	if len(s) >= 32 {
		return checkKeyLen([]byte(s))
	}
	return nil, errors.New("must be 32 bytes encoded as hex/base64, or a raw string of at least 32 bytes")
}

func checkKeyLen(b []byte) ([]byte, error) {
	if len(b) != 32 {
		return nil, fmt.Errorf("decoded key is %d bytes, want 32", len(b))
	}
	return b, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}

// envList parses a comma-separated list, trimming blanks. "none" yields an
// empty list so network lookups can be disabled in one word.
func envList(key string, def []string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if strings.EqualFold(v, "none") {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}
