# Backlog

Deferred work, in rough priority order. Nothing here is started; items move out
of this file when they are scheduled into [DEVELOPMENT.md](DEVELOPMENT.md).

Priority order:

1. **M3** — ONNX CLAP/MERT, `sqlite-vec`, similarity endpoints.
2. **M4** — vibe engine and Web UI.
3. The items below.

---

## B-1. Romanised / CJK fuzzy search

**Status:** Designed, not scheduled. Target: after M3, or whenever search
quality becomes a blocker.

### The problem

Search is a literal `LIKE '%query%'` match on `artists.name`, `albums.name`,
and `tracks.title`. That fails the moment the user and the library disagree
about script:

| User types | Library has | Today |
|---|---|---|
| `ryujin` | `류진` | ✗ no match |
| `류진` | `ryujin` | ✗ no match |
| `zhou jielun` | `周杰倫` | ✗ no match |
| `zjl` | `周杰倫` | ✗ no match |
| `ryu jin` | `Ryujin` | ✗ (space mismatch) |
| `Björk` | `Björk` | ✓ (exact) |
| `bjork` | `Björk` | ✗ (no diacritic folding) |

Symfonium users on a CJK-heavy library feel this immediately: the phone
keyboard is Latin, the metadata is not.

### Where the fix belongs: the server

Symfonium is a **client**; matching happens in our SQL. The OpenSubsonic
contract is:

```
GET /rest/search3?query=ryujin&artistCount=20&albumCount=20&songCount=50
```

The client sends a string and renders whatever we return. It does not ship the
library, cannot re-rank what it never received, and has no per-server
transliteration data. A Symfonium user with 20k tracks has an on-device
metadata cache for offline browsing, but search against a server provider is a
server round-trip.

So: **normalise and index on the server; every client improves with no app
change and no release cycle.** That is the whole argument for doing it here
rather than in "the app".

Caveat to verify on-device: some clients post-filter search results by
substring (they would drop a romanised hit whose display title is CJK). Worth a
30-second test in Symfonium before committing to the ranking design; if it
does post-filter, server-side work is still correct but the client would need
to trust server results.

### Design

**1. A shadow search column per entity.**

```sql
-- migration 000N_search_index.sql
ALTER TABLE artists ADD COLUMN search_text TEXT NOT NULL DEFAULT '';
ALTER TABLE albums  ADD COLUMN search_text TEXT NOT NULL DEFAULT '';
ALTER TABLE tracks  ADD COLUMN search_text TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_artists_search ON artists(search_text);
CREATE INDEX idx_albums_search  ON albums(search_text);
CREATE INDEX idx_tracks_search  ON tracks(search_text);
```

`search_text` holds every variant, lowercased, space-separated:

```
track "류진" by "ITZY"
  search_text = "류진 itzy ryujin itzy rj"
                 ^original  ^romanised  ^initials
```

**2. A normalisation pipeline, implemented once in Rust.**

This is a pure, synchronous, allocation-bounded function — exactly what the
compute plane exists for. New FFI:

```c
char *soncore_search_normalize(const char *text);  /* caller frees with soncore_free_string */
```

Pipeline:

| Step | Example |
|---|---|
| NFKC + fullwidth → ASCII | `Ｒｙｕｊｉｎ` → `Ryujin` |
| Case fold | `RYUJIN` → `ryujin` |
| Strip diacritics | `Björk` → `bjork` |
| Tokenise / collapse punctuation | `Ryu-Jin!` → `ryu jin` |
| Transliterate non-Latin | `류진` → `ryujin`, `周杰倫` → `zhou jie lun`, `Борис` → `boris` |
| Add the space-free form | `ryu jin` → `ryujin` |
| Add initials of romanised tokens | `zhou jie lun` → `zjl` |

Output is the space-joined variant set. Query normalisation uses the same
function, so `류진` and `ryujin` both produce `ryujin` (plus the original), and
either direction matches.

**3. Query side.**

```sql
WHERE t.search_text LIKE '%' || ?normalized || '%'
```

Keep the existing per-column match as an additional OR so behaviour never
regresses. `LIKE %x%` on a 2k-row table is sub-millisecond; at 100k tracks it
is tens of milliseconds, which is fine. An FTS5 index is an optimisation, not a
requirement (see constraints below).

**4. Ranking** (phase 2): exact title → title prefix → title substring →
artist/album match. Today ordering is `ORDER BY name COLLATE NOCASE`, which
would put a romanised hit in an arbitrary place.

### Script coverage, honestly

| Script | Approach | Quality |
|---|---|---|
| Hangul | syllable → roman table (algorithmic) | Good; slight differences from official Revised Romanisation are irrelevant for search |
| Kana | kana → romaji table | Exact |
| Hanzi | dictionary lookup (primary reading) | Good for common readings; polyphones may pick the wrong one |
| Kanji | dictionary gives Chinese pinyin, **not** Japanese reading | **Weak** — `龍神` → `long shen`, not `ryuujin`. Needs a Japanese reading dictionary (kakasi/IPADIC) to fix |
| Cyrillic / Greek | transliteration tables | Good |
| Latin + diacritics | fold | Exact for search purposes |

The kanji gap is the one real limitation. Mitigations, in order of cost:

1. Accept it for v1; most Japanese library titles carry kana readings or are
   already romanised in tags.
2. Add a small kana/kanji reading dictionary ( ~50k entries, few MB) later.
3. Let users add per-track "search aliases" (also solves stage names like
   `Jay Chou` → `周杰倫`, which is *not* a romanisation problem at all).

### Verified constraints (checked while writing this)

* **FTS5 is not compiled into `mattn/go-sqlite3` by default** —
  `CREATE VIRTUAL TABLE ... USING fts5(...)` fails with
  `no such module: fts5`. It works with `-tags sqlite_fts5`, and the `trigram`
  tokenizer then matches substrings (`ryu` inside `ryujin`). Since the default
  build must stay `go build`, the shadow-column + `LIKE` plan is the v1; FTS5
  is a later optimisation behind a build tag.
* Rust crates exist and are current: `unidecode` 0.3.0 (Python-Unidecode port,
  covers CJK), `deunicode` 1.6.2, `pinyin` 0.11.0. `unidecode` alone covers
  Hangul, kana, Hanzi (common readings), Cyrillic and Greek, so v1 needs no new
  data files.
* Backfill cost: ~1,931 tracks → a few seconds, as a second pass in the
  analyzer/scan pipeline.

### Phases

| Phase | Scope | Effort |
|---|---|---|
| P1 | Rust `search_normalize` + FFI + migration + backfill + `Search3` uses `search_text` | ~1 day |
| P2 | Initials, space-free variants, relevance ranking | ~0.5 day |
| P3 | Optional FTS5/trigram index behind a build tag; alias table for stage names | ~1 day |

Tests: table-driven Rust cases per script; a Go test that seeds `류진` /
`周杰倫` / `Борис` and asserts Latin queries match; a manual Symfonium check.

### Why this is deferred

It touches schema, the FFI surface, search SQL, and ranking — four things M3 is
about to touch anyway (`sqlite-vec` migration, embedding FFI, similarity
ranking). Doing it once, after the embedding work settles, avoids two
migrations and two ranking rewrites.

---

## B-2. ffmpeg decode fallback for unsupported formats

**Status:** Known gap.

symphonia 0.5 has no Opus decoder, and APE/WavPack are unsupported too. Those
tracks are currently analysed as `unsupported:<ext>` and skipped, even though
they stream fine.

Options:

* Shell out from Go: `ffmpeg -i in -f f32le -ac 1 -ar 11025 -` and feed the
  samples to a new Rust entry point (`soncore_analyze_pcm`). Keeps Rust free of
  process spawning; Go already owns ffmpeg.
* Accept the gap: this library is 1,929 FLAC + 1 MP3 + 1 Opus.

Prerequisite for a real decision: how common Opus/APE libraries actually are
among users.

## B-3. Publish analysis through OpenSubsonic

**Status:** Data exists, no consumer yet.

`track_audio_features` holds BPM, Camelot key, LUFS and timbre, but no endpoint
returns them. OpenSubsonic has no standard field for this, so any exposure is an
extension (e.g. `soncoreExtensions` with `bpm`/`key` on `Child`). Do it when a
client (Web UI mix builder, or Symfonium via a feature request) actually needs
it.

## B-4. Lyrics provider hardening

**Status:** Works; unofficial endpoints are fragile.

* NetEase and QQ are unofficial and can rate-limit or change shape. LRCLIB is
  primary. Add a circuit breaker so a persistently failing provider is skipped
  for a while instead of costing 6 s per track.
* Bilingual lyrics: NetEase/QQ return translations; we currently only flag
  `lang: "multi"` and drop the translation text. Emitting both tracks is a
  small client-facing win.
* Store the provider response body hash so a "lyrics changed upstream" refresh
  can be detected cheaply.

## B-5. Similarity score calibration and whitening

**Status:** Deliberately deferred until embeddings exist.

Hand-crafted acoustic vectors cluster: unrelated but equally loud, equally
bright tracks score 0.9+. Two candidate fixes, both better evaluated on real
embedding data:

* Per-library standardisation (z-score each dimension before weighting), which
  needs cached library stats and a vector-rebuild policy.
* Score calibration (map raw cosine through a fitted curve) so "0.8" means
  something consistent across libraries.

Neither changes the API contract. Revisit after CLAP embeddings land, since
embeddings usually need no whitening and would invalidate any calibration
fitted now.

## B-6. Vector table maintenance

**Status:** Accepted debt.

* Vectors are rebuilt lazily at boot and after analysis, never garbage
  collected in bulk. A compaction pass for `track_vectors` may be worth adding
  if the library churns a lot.
* `findSonicPath` uses a greedy walk, not A*. It satisfies the spec contract
  and is bounded, but a real graph search (beam/A* with the target vector as
  heuristic) would give shorter paths. Only worth doing once embeddings make
  the neighbourhood meaningful.

## B-7. MERT embeddings and a model helper

**Status:** Deferred after M3; CLAP covers the need.

* **MERT** (m-a-p/MERT-v1-95M) is music-specific and would likely beat CLAP on
  instrumental similarity for classical/jazz. There is no ONNX export we can
  verify here, and it is another ~300 MB model. Revisit when a user actually
  hits the ceiling of CLAP on instrumental catalogues.
* **Model helper:** `soncore fetch-model clap` (or a `make model` target) that
  downloads the quantised audio tower, verifies a SHA-256, and writes it to
  `data/models/`. Today the operator has to find and place the file manually —
  documented but unfriendly.
* **Model metadata:** record the model's SHA-256 in `track_embeddings` rather
  than only a name, so an accidental swap of the same filename is detected.
* **Windowing:** long tracks (> 10 min) are sampled at three fixed offsets.
  A smarter pass (energy-weighted windows) would help ambient/live material.

## B-8. Local model for the vibe prompt

**Status:** Explicitly out of scope for M4.

`parseVibe` is a keyword table. A small local model (ONNX, a few hundred MB at
most, or a tiny fine-tuned classifier) could map free-form prompts onto the
same parameter struct. Requirements if it happens:

* runs in-process on the N150, no network;
* returns the same `applied` explanation, or a confidence the UI can show;
* degrades to the keyword parser when no model is configured.

Nothing about the API changes, which is why this is additive.

## B-9. Collaborative playlists (two-user taste)

**Goal.** Playlists shared between users, either curated together or generated
from both listeners' histories.

**Two shapes, to be decided by the first real use:**

* **Manual shared playlist** — an owner invites members; everyone can add,
  remove and reorder. Trading in "who added what" is part of the appeal.
* **Dynamic duet** — generated from two users' taste. Two policies:
  * *intersection*: only tracks both listeners are likely to finish (safe,
    smaller, good for shared listening);
  * *union / blend*: one half from each taste region, interleaved and ordered
    as a set (broader, better for discovery between two people).

**What it needs:**

* Playlist membership (ACL): owner, members, read vs write.
* Multi-user taste aggregation in `internal/recommend` (a user set, not a
  single `UserID`), with per-user suppression still applying.
* Fairness: cap how much one member can dominate a blended playlist.
* Regeneration semantics: same stable playlist id, but `changed` bumps when
  either member's taste shifts enough to refresh.
* Privacy: invitations only; no implicit exposure of anyone's history.
* UI: member list, policy switch (intersect/blend), per-track "from A / from B"
  hints, and a clear indication that the playlist is generated.

**Open questions.** Default policy; whether a skip by one member vetoes a track
for both; how to split scrobbles when two people listen together; whether a
member leaving should freeze or delete the playlist.

---

## B-10. Seeded UMAP and a stable acoustic-map projection

**Goal.** Keep the map's spatial memory across scans and separate local
neighbourhoods better than PCA-2 can.

**Why.** The shipped map is a deterministic PCA-2 view. It is honest (PC1/PC2
explained variance is displayed) and fast, but CLAP vectors are anisotropic and
the top two components are a global, linear shadow: clusters that are obvious
in cosine space can overlap. Adding or removing tracks also shifts the mean and
the components, so every coordinate moves after a scan.

**Plan.**

* Run seeded UMAP server-side over the same vectors, with PCA-2 as the fast
  fallback when UMAP fails or the library is tiny.
* Persist `map_x`/`map_y` and a `projection_version` (migration), rebuild only
  on demand or when the vector set/model changes; the API serves stored
  coordinates instead of recomputing on every TTL expiry.
* Keep the current rendering contract: robust scaling, clusters, explained
  variance, axis correlations, same-space neighbours, list fallback.
* Add a deterministic small-library test and a visual smoke test against the
  1,931-track reference library.

**Open questions.** Whether UMAP's kNN graph uses the same space as the map
(acoustic vs embedding), how to animate a rebuild without destroying spatial
memory, and whether the projection should be shared across users (it is
library-wide, not per-user).

---

## B-11. Sidebar and visual refresh for the web UI

**Goal.** Make the desktop shell feel like a music client rather than an admin
panel with a list of links.

**Why.** The sidebar is functional but flat: eleven equal-weight links, limited
grouping, and a small icon rail that does not carry much hierarchy. The mobile
More sheet and player dock are stronger than the desktop chrome.

**Scope, when scheduled:**

* group links into library, discovery and system sections;
* strengthen the active state, spacing and type scale;
* move admin-only users/connections behind a secondary group;
* review the 56 px rail versus a labelled compact mode;
* audit empty states, density and focus states at the same time.

**Not scheduled.** This is visual debt, not a correctness issue. See
`docs/WEBUI.md#known-ui-debt-not-scheduled`.

---

## B-12. Client-side playlist discovery and the own-client question

**Problem.** OpenSubsonic is pull-only. The server regenerates playlists in
place with stable ids, but a client that caches `getPlaylists` may not show a
**new** playlist until it refreshes the list or restarts. Symfonium, the
reference client, syncs its playlist list on open; in our testing a restart is
sometimes needed for a new entry. The server cannot push an event.

**What we can do server-side.** Stable ids, `changed`/`validUntil` hints,
content-addressed covers, a web UI that fetches fresh state, and clear
documentation (`docs/CLIENT-QUIRKS.md`). Changing playlist ids to force a
refresh is not acceptable: it duplicates playlists and breaks bookmarks.

**Options considered.**

1. **Document and live with it.** Current choice. Clients remain independent;
   mature clients keep improving.
2. **Client-specific integration.** Not viable across every Subsonic client.
3. **First-party mobile client.** Solves push/background sync and playlist
   discovery, but duplicates Symfonium, fragments the ecosystem, locks users
   into our client for server features, and adds a second UI/release pipeline.
   Not planned while the server can stay a good OpenSubsonic citizen.

**Revisit if** OpenSubsonic gains server push/deep-link support, a major client
exposes a usable playlist-sync hook, or playlist discovery becomes the main
adoption blocker. Until then, the web UI is the canonical place to see the
current generated set.

---

## B-13. Bounded vector retrieval for vibe and saved mixes

**Problem.** `vibe.Search` and the prompt-less `generateMix` path still call
`AllTrackEmbeddings`/`AllTrackVectors` and build full-library maps before
ranking. The 2026-12 audit fix capped the expensive parts — MMR candidates,
clustering input, and explore projections — but the initial vector load is
still O(N) memory per interactive request. At 2k tracks this is invisible; at
100k it is hundreds of megabytes and a multi-second stall.

**Current mitigation.** Deterministic clustering sample, `MaxCandidates` on
MMR, cache-before-load and singleflight for `/api/explore`, and cancellation
checks in the outer loops.

**Proposed fix.** Resolve lexical/metadata matches first, use `sqlite-vec` kNN
to produce a bounded candidate id set, then fetch vectors only for those ids
(`WHERE track_id IN (...)`). Saved mixes should share the same bounded
retrieval path instead of rebuilding the pool from the whole library.

**Revisit if** the reference library grows past ~10k tracks, or a vibe query
starts taking more than a second on the N150.

---

## B-14. Per-listen session keys for scrobble deduplication

**Problem.** `RecordScrobbleCounted` merges reports for the same user+track
inside a 30-minute window. That is correct for duplicate client reports (a
Subsonic scrobble plus an OpenSubsonic stop), but a track genuinely played
twice inside the window still produces one counted listen. The reverse mistake
— splitting duplicate reports — would double-count, so the merge stays until
clients can identify a listen explicitly.

**Current mitigation.** Now-playing pings no longer count as plays, a
skip→completion transition moves the counter, and `completion` is clamped to
`[0,1]`.

**Proposed fix.** Accept an optional per-listen session id on `scrobble` /
`reportPlayback`, merge only when the id matches, and fall back to the current
time window for clients that do not send one. The first-party player can send
its `loadToken`; other clients degrade to today's behaviour.

**Revisit if** repeat-listening signals become important for "On Repeat" or
taste weighting, or a client starts sending a stable session id.

---

## B-15. Per-user play counters

**Problem.** `tracks.play_count`, `skip_count`, and `last_played_at` are still
library-wide columns. Stars, ratings, taste and `getTopSongs` are now per user,
but library sorts (`sort=plays`) and the global counters remain aggregate. On a
multi-user install one account's listening shapes another account's
library-wide "most played" ordering.

**Current mitigation.** `TrackTaste` reads `playback_events` per user,
`getTopSongs` ranks by the caller's counted events, and stars/ratings live in
`user_annotations`. The global counters are retained only for cheap
library-wide stats.

**Proposed fix.** Add a `user_track_stats` table (or a materialised per-user
projection of `playback_events`) and scope the remaining play-count reads and
sorts by `user_id`. Keep the global columns as an optional household dashboard
aggregate, or drop them once no query depends on them.

**Revisit if** a second regular user joins, or the Stats page grows per-user
listening views.

## B-16. Choose the cluster count from cluster quality

**Problem.** `autoClusterCount` (ADR-057) picks `k` from the amount of evidence
with `sqrt(n/8)`, clamped to 2–6. That is a drawer-size heuristic, not a claim
that the library divides cleanly into that many regions. Some libraries have
two clean regions and six noisy ones; a listener with broad taste may need more
playlists than a metal-only account with the same play count.

**Current mitigation.** The 2–6 clamp keeps the drawer usable, disjoint clusters
are skipped by `overlapsAny`, and each cluster must reach `minClusterTracks`
before it becomes a playlist.

**Proposed fix.** Evaluate candidate `k` values against cluster quality rather
than size: silhouette on a deterministic sample, plus how much the resulting
playlists overlap and whether each has a distinct anchor. Rank `k` by a
combined score, and let the winning count vary per user. Measure the cost on
the 1,931-track reference library before enabling it by default; the refresh
already runs per user.

**Revisit if** users report too many near-duplicate mixes or ask why a broad
library only produced two or three.

## B-17. Anchor naming for multi-modal artists

**Problem.** A taste cluster can be named after the artist that supplies 40 % of
its seed plays (ADR-057), but some artists make deliberately different music
(Björk, Radiohead, Ling Tosite Sigure). Naming two different clusters after the
same artist is avoided by the uniqueness check, which then falls back to a
genre or tempo label — the second cluster loses the useful anchor.

**Current mitigation.** Only one cluster can take an artist name; the rest fall
back to genre/tag-pair/mood and the reason line still lists the seed artists.

**Proposed fix.** Treat the anchor as artist **plus** a second axis (era, album,
energy band, or a co-listen neighbour) and allow distinct clusters to share the
artist with a qualifier, e.g. `For You · Radiohead · Late` vs
`For You · Radiohead · Guitars`. Test whether the qualifier is learnable from
the existing features or needs album/era metadata. Keep the name frozen per
slot (ADR-057) so the qualifier does not churn.

**Revisit if** the reference library grows a second album by an artist that
already anchors a cluster, or users say two mixes feel like the same station.

## B-18. Save a dynamic playlist as a personal copy

**Problem.** Generated playlists are rewritten in place on every refresh
(ADR-057). A listener who likes the current selection cannot keep it: they can
import the playlist into a client, but the server copy moves on at the next
regeneration, and a client-local edit is not visible to the other clients.
There is also no way to start from a generated set and keep curating it, because
non-admin accounts cannot edit the generated playlist at all.

**Proposed fix.** A first-party "save a copy" action on a recommendation (web UI
plus `/api`) that materialises the playlist's current tracks into a new ordinary
playlist owned by the listener: a fresh `p…` id, `is_dynamic = 0`, the composed
cover copied or regenerated, and a default name such as
`<anchor> (saved 2026-12-08)`. Leave the generated playlist untouched. Copying
twice must not duplicate a playlist silently — either reuse the previous copy
for the same recommendation and day, or ask for a name. Record the source
recommendation id and generation timestamp so the copy can explain where it came
from. OpenSubsonic has no copy method, so this is a web-UI/`/api` action; a
Subsonic client cannot trigger it.

**Revisit if** listeners keep importing generated playlists into clients to
freeze them, or ask for "turn this mix into a playlist I can edit".

## B-19. Redesign the telemetry page

**Problem.** The telemetry page is a wall of static numbers. It has no time
axis, no shape, and no split between "is the server healthy" and "what am I
listening to". Two of its five sections are just lists (Most played, Recent
plays), and the second duplicates what the home page already shows. "Skip rate"
and "avg completion" appear without a baseline, so 25 % means nothing. Nothing
explains what analysis coverage is still missing or why, and the page looks the
same for a library of 20 tracks and one of 20,000.

**What the server already knows and does not show.**

- Playback events carry `started_at`, `played_ms`, `completion_ratio`,
  `was_skipped` and `session_id`, so plays/listening minutes per day and per
  hour, completion distribution, skip rate trend and session length are all one
  aggregate away.
- `tracks` carries `format`, `bitrate`, `sample_rate`, `channels`,
  `bit_depth` and `created_at`: format mix, average bitrate, and how the library
  grew over time.
- `track_audio_features` and `track_vectors_embed` give coverage per analyzer
  version, plus the distribution of BPM/key/energy and the skip rows that
  explain why some files are not analysed.
- Scan state, analyzer backfill queue, Last.fm outbox depth and failures,
  `smart_mixes`/recommendation state, DB and cover-cache size.

**Proposed redesign.** Three audiences, three sections, in this order.

1. **Listening** (personal, default view). A plays-per-day sparkline for the
   last 90 days and an hour-of-day heatmap; listening minutes; completion
   histogram (finished / partial / skipped); top artists, albums and genres by
   *listening time* rather than play count; new-vs-repeat split; longest
   sessions. Keep "Most played" but rank by plays, not by average completion —
   the current ordering puts one-play tracks on top.
2. **Library** (what the catalogue is). Counts, duration and size totals,
   format/bitrate mix, genre distribution, growth by month, and analysis
   coverage split into "analysed", "pending", "skipped (unsupported codec)" with
   the reason. Make the progress bars explain the remainder instead of just
   showing a percentage.
3. **System** (operator). Scan status and last-scan duration/failures, analyzer
   and embedding queue depth, Last.fm outbox failures, recommendation
   generation times, DB/WAL/cache size, version and uptime. Admin-only.

Add a short "how to read this" line per section rather than a subtitle that
covers everything. Empty states should say what will appear once there is
listening.

**Constraints.** No chart dependency: hand-rolled SVG sparklines and bars, sized
in the existing Tailwind utilities, inside the initial-route bundle budget.
Everything must read without colour and respect `prefers-reduced-motion`.
Time series need an explicit timezone note (server stores UTC).

**API shape.** Extend `/api/stats` with `libraryByFormat`, `growthByMonth` and
`analysisCoverage`, and add `/api/stats/listening?days=90` for the time series.
Keep one request for the header counters so the page paints immediately; the
charts can load after it.

**Open questions.** Should a non-admin see the System section at all (today
`/api/stats` is session-only, not admin)? Does "Most played" belong on the home
page instead of here? Is per-day granularity enough, or does the page need
per-week for libraries with a long history?

**Revisit if** the page is the first thing a new self-hoster opens and cannot
tell whether the scanner is working.
