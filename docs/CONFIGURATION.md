# Configuration

Everything is environment-driven so the binary drops into a systemd unit
without a config file. See [deploy/soncore.env.example](../deploy/soncore.env.example).

| Variable | Default | Purpose |
|---|---|---|
| `SONCORE_BIND_ADDR` | `127.0.0.1:4533` | Listen address (keep on loopback behind NGINX) |
| `SONCORE_MUSIC_DIR` | `/srv/music` | Library root |
| `SONCORE_DATA_DIR` | `./data` | SQLite DB, secret key, caches |
| `SONCORE_SECRET_KEY` | auto-generated | 32-byte key (hex/base64/raw) for AES-256-GCM |
| `SONCORE_TRUST_PROXY` | `false` | Honour `X-Forwarded-*` / `X-Real-IP` |
| `SONCORE_PUBLIC_URL` | *(derived from request)* | External base URL, e.g. `https://music.example`; used for Last.fm callbacks |
| `SONCORE_DEFAULT_FORMAT` | `json` | Response format when `f` is absent (`json`/`xml`) |
| `SONCORE_SCAN_ON_START` | `true` | Initial library scan |
| `SONCORE_SCAN_INTERVAL` | `1m` | Periodic quick scan (`0` disables; Navidrome-like 1m default) |
| `SONCORE_SCAN_WORKERS` | `NumCPU/2` | Metadata parse concurrency |
| `SONCORE_ALLOW_MASS_DELETE` | `false` | Allow a scan to prune when the music root yields no files or loses >80% of the library (unmounted-drive guard) |
| `SONCORE_ANALYZE_ON_START` | `true` | Backfill analysis at boot |
| `SONCORE_ANALYZE_WORKERS` | `1` | DSP workers (keep small on low-power boxes) |
| `SONCORE_LYRICS_PROVIDERS` | `lrclib,netease,qq` | Lyrics waterfall order; `none` = local only |
| `SONCORE_LYRICS_TIMEOUT` | `8s` | Per-provider budget |
| `SONCORE_LYRICS_NEGATIVE_TTL` | `336h` | Negative lyrics cache |
| `SONCORE_EMBED_MODEL` | *(unset)* | CLAP audio tower ONNX; enables embeddings |
| `SONCORE_EMBED_TEXT_MODEL` | *(unset)* | CLAP text tower (semantic prompt search) |
| `SONCORE_EMBED_TOKENIZER` | *(unset)* | HuggingFace `tokenizer.json` |
| `SONCORE_FFMPEG` / `SONCORE_FFPROBE` | `ffmpeg` / `ffprobe` | Tool paths |
| `SONCORE_ADMIN_USER` | `admin` | Bootstrap username |
| `SONCORE_ADMIN_PASSWORD` | generated | Bootstrap password (logged once) |
| `SONCORE_ALLOW_INSECURE_LEGACY` | `false` | Allow plaintext `p=` over HTTP (debug only) |
| `SONCORE_ONLINE_ART` | `true` | Fetch missing art from Deezer/iTunes (keyless) |
| `SONCORE_LASTFM_API_KEY` / `SONCORE_LASTFM_SECRET` | — | Enable Last.fm scrobbling |
| `SONCORE_LASTFM_BASE_URL` | `https://ws.audioscrobbler.com/2.0/` | Last.fm-compatible endpoint |
| `SONCORE_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `SONCORE_SESSION_TTL` | `720h` | Web UI session lifetime |

## Secrets

- Subsonic token auth requires verifying `md5(password + salt)`, so plaintext
  passwords are sealed at rest with AES-256-GCM under `SONCORE_SECRET_KEY`. A
  stolen database without the key is useless.
- If the key is omitted, `$SONCORE_DATA_DIR/secret.key` is created with mode
  `0600`. Back it up with the database; losing it invalidates sealed Subsonic
  passwords and Last.fm session keys.
- The process should stay on loopback and be fronted by TLS-terminating NGINX.
- Legacy `p=` is plaintext by design and rejected over cleartext HTTP unless
  `SONCORE_ALLOW_INSECURE_LEGACY=true`. Over HTTPS, `p=enc:<hex>` (what
  OpenSubsonic clients send), bare hex and raw plaintext are all accepted.

## Last.fm

New Last.fm API accounts require Pro; an existing key keeps working.

Set the API account's callback to
`https://your-host/api/scrobblers/lastfm/callback`. The server also sends a
`cb` parameter built from `SONCORE_PUBLIC_URL`, or from the request host and
`X-Forwarded-*` headers when that is unset. This makes the redirect work even
when the API account is shared or its registered callback points elsewhere.

The Connections page opens Last.fm in the same tab and returns to the callback,
which completes the link and redirects to `/connections?lastfm=connected`. The
“paste a token” field is a secondary fallback for a client/browser that cannot
follow that redirect. Session keys are sealed with the server secret and
scrobbles go through a retrying queue.
