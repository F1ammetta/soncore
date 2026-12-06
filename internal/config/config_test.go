package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDefaultsAndKey(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(200 - i)
	}
	t.Setenv("SONCORE_DATA_DIR", dir)
	t.Setenv("SONCORE_MUSIC_DIR", dir)
	t.Setenv("SONCORE_SECRET_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("SONCORE_DEFAULT_FORMAT", "")
	t.Setenv("SONCORE_PUBLIC_URL", "https://music.example/")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.BindAddr != "127.0.0.1:4533" {
		t.Fatalf("bind addr = %q", cfg.BindAddr)
	}
	if cfg.DefaultFormat != "json" {
		t.Fatalf("format = %q", cfg.DefaultFormat)
	}
	if string(cfg.SecretKey) != string(key) {
		t.Fatal("secret key mismatch")
	}
	if cfg.ScanWorkers < 1 {
		t.Fatalf("workers = %d", cfg.ScanWorkers)
	}
	if cfg.PublicURL != "https://music.example" {
		t.Fatalf("public url = %q", cfg.PublicURL)
	}
	if cfg.ScanInterval != time.Minute {
		t.Fatalf("scan interval = %v, want 1m", cfg.ScanInterval)
	}
}

func TestGeneratedKeyPersists(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SONCORE_DATA_DIR", dir)
	t.Setenv("SONCORE_MUSIC_DIR", dir)
	t.Setenv("SONCORE_SECRET_KEY", "")

	first, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if string(first.SecretKey) != string(second.SecretKey) {
		t.Fatal("generated key did not persist across loads")
	}

	st, err := os.Stat(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("secret key mode = %o, want 600", st.Mode().Perm())
	}
}

func TestRejectsBadFormat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SONCORE_DATA_DIR", dir)
	t.Setenv("SONCORE_MUSIC_DIR", dir)
	t.Setenv("SONCORE_SECRET_KEY", "")
	t.Setenv("SONCORE_DEFAULT_FORMAT", "yaml")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for unsupported format")
	}
}

func TestDecodeKeyRawBase64Looking(t *testing.T) {
	// 32 printable characters that also happen to be valid base64 (it decodes
	// to 24 bytes). The raw fallback must still win.
	raw := "abcdefghijklmnopqrstuvwxyz123456"
	key, err := decodeKey(raw)
	if err != nil {
		t.Fatalf("decodeKey(%q): %v", raw, err)
	}
	if string(key) != raw {
		t.Fatalf("decodeKey(%q) = %q, want the raw string", raw, key)
	}
}

func TestRejectsShortKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SONCORE_DATA_DIR", dir)
	t.Setenv("SONCORE_MUSIC_DIR", dir)
	t.Setenv("SONCORE_SECRET_KEY", "too-short")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for short key")
	}
}
