# Known client quirks

Soncore speaks OpenSubsonic, so the client decides when it refreshes. Several
behaviours that look like server bugs are actually client-side cache or sync
decisions. This page records them so they do not get “fixed” by changing IDs or
inventing non-standard APIs.

## Playlists

### New playlists do not appear automatically

**Symptom.** Soncore creates a new generated playlist, but it is missing from
the client’s playlist list until the client is restarted or manually synced.

**Why.** OpenSubsonic is pull-only. There is no server-to-client
“playlist created” event. Clients cache `getPlaylists` and decide when to fetch
it again. Symfonium, the reference client, does this on open/sync; in our
testing a restart is sometimes needed before a *new* list entry appears.

**Server-fixable?** No. Changing the playlist ID or rebuilding the response
does not push anything; it only breaks caches and stable links.

**Workarounds.**

- Refresh/sync the client’s library or playlists.
- Restart the client if the new list entry still does not appear.
- Open the embedded web UI, which fetches fresh data on page load and shows the
  new playlist immediately.
- Treat the web UI as the canonical place to see the current generated set.

### A renamed generated playlist can look duplicated

**Symptom.** After upgrading, the client shows both `For You · Mix 1` and a new
anchor name such as `For You · K-Pop` with the same tracks.

**Why.** Older Soncore versions named clusters `For You · Mix 1..N`. They are
renamed once to an anchor (ADR-057), but a client that imported the old name
keeps its local copy; the server has only one row and one ID. Names are frozen
per slot after that, so this happens once.

**Workarounds.** Delete the old `For You · Mix N` playlist in the client and
keep the anchor-named one. Do not recreate it: the ID is the same and the
scheduler would rewrite it.

### Existing playlist contents can look stale

**Symptom.** A generated playlist exists but its tracks look old.

**Why.** The playlist ID is stable and its contents are rewritten in place.
Clients fetch `getPlaylist` on open; some keep a cached copy longer.
`changed` and `validUntil` are hints, not a guarantee that every client honours
them.

**Workarounds.** Reopen the playlist, pull to refresh, or use the web UI.
Restarting is only needed when the *list of playlists* is stale, not usually for
the contents of one you already have open.

### Playlist covers can look old

**Symptom.** A regenerated or custom playlist cover does not change.

**Why.** Cover art is content-addressed (`pl-<id>-<hash>`) and served as
immutable. A client that caches by the bare `pl-<id>` form keeps its old copy
until it revalidates.

**Server-fixable?** Partly: the published `coverArt` id changes when the cover
changes. Clients that ignore the returned id cannot be forced to refresh.

**Workarounds.** Reopen the playlist, clear the client’s image cache, or use the
web UI.

### Do not churn playlist IDs to force a refresh

A new ID for every regenerate would make clients show duplicate playlists and
break bookmarks, saved links and recommendation history. The stable ID plus
`changed`/`validUntil` is the intended contract; the missing piece is client
push, which the protocol does not have.

## Analysis coverage

### Opus, APE and WavPack are indexed and streamed but not analysed

**Symptom.** These files appear in the library and play, but are missing from
the acoustic map, similarity results and analysis badges.

**Why.** The Rust decoder uses Symphonia 0.5. It has no Opus decoder, and some
other containers/codecs (APE, WavPack) are not decoded by the current build.
The analyzer records an `unsupported:` skip row so it does not retry forever.

**Server-fixable?** Yes, eventually: an ffmpeg PCM fallback is backlog B-2. It
trades a slower analysis path for coverage. Until then this is a known format
limit, not a scanner bug.

### Analysis is bounded for streaming

Tracks are decoded mono at 11,025 Hz with a 600 s cap. Very long DJ mixes are
analysed from a bounded window, so their descriptors describe that window, not
every section. This is deliberate: analysis must never make playback stutter.

## Playback and scrobbling

### Completion and skip data depend on the client

The server records what a client reports. A bare scrobble has no position, so
it contributes to the play count but not to completion. The web UI reports
pause/skip/end with positions; other clients vary. Two clients can therefore
produce different `TrackTaste` for the same listening.

**Workaround.** Use the first-party web UI when you care about completion
telemetry; treat other clients’ scrobbles as play counts.

### Duplicate scrobbles are merged, not additive

Reports for the same user/track within 30 minutes are merged so a pause or a
seek does not count as a second play. A client that sends a new report after
that window creates a new event. This is intentional; it is also why importing
historical data needs a separate bulk importer rather than the normal scrobble
path.

## Streaming

### Direct play is the default

`stream` with no `format` serves the original file with Range support. Only an
explicit `format` triggers ffmpeg (always with `-vn` so embedded art is not
sent as video). A client that asks for a format gets a transcode even if it
could direct-play; that is a client choice, not a server default.

### Gapless is client-dependent

Soncore serves gapless-aware files directly, but whether playback is actually
gapless depends on the client and its audio pipeline. The protocol has no
“gapless” negotiation.

## Clients we have tested

| Client | New playlist list | Existing contents | Notes |
|---|---|---|---|
| Embedded web UI | Immediate on page load | Fresh on open | Canonical view; no push needed |
| Symfonium | Sync/restart may be needed | Refresh on open | Reference client; list sync is client-side |
| Feishin | Refresh on open | Refresh on open | Desktop client; MPRIS/D-Bus ids are safe |
| Amperfy / Supersonic / others | Client-dependent | Client-dependent | Same OpenSubsonic pull model |

## Why not build our own client?

A first-party mobile client could add server push, background sync and a
purpose-built playlist view. It would also:

- fragment the client ecosystem and duplicate mature clients such as Symfonium,
- lock users into our client to get features the server cannot expose,
- add a second UI, release pipeline and platform matrix to maintain.

That is not a good trade for a server whose value is the library and the
analysis. We document the client-side limits instead and revisit a first-party
client only if OpenSubsonic gains push/deep-link support or a client exposes a
usable sync hook. See BACKLOG B-12.

## What the server does provide

- Stable, D-Bus-safe IDs across rescans.
- `changed` and `validUntil` hints on generated playlists.
- Content-addressed playlist cover IDs so covers can change safely.
- A web UI that always fetches the current state.
- This page, so the limitation is visible before it becomes a bug report.
