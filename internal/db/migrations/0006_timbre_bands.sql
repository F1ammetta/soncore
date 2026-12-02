-- 0006_timbre_bands.sql — octave-band timbre descriptor.
--
-- The first similarity vector (0005) was built from global statistics only
-- (tempo, loudness, energy, brightness, key), which cannot tell a guitar mix
-- from a synth mix: both are loud, bright and energetic. Relative energy per
-- octave band is a real timbre signal and costs nothing extra to compute — it
-- comes out of the STFT pass that already runs.
--
-- That widens the vector from 14 to 22 dimensions, and vec0 cannot alter a
-- column width in place, so the index is recreated. Vector rebuilds are
-- automatic: the next start's BackfillVectors finds zero rows and refills.

ALTER TABLE track_audio_features ADD COLUMN band_shares TEXT; -- JSON array of 8 shares

-- Analysis versioning: a DSP change that adds or alters a descriptor bumps
-- AnalyzerVersion, and rows written by an older kernel are dropped at boot so
-- the backfill recomputes them. Without this, old rows would keep NULL fields
-- forever because the backfill only looks for tracks with no row at all.
ALTER TABLE track_audio_features ADD COLUMN analyzer_version INTEGER NOT NULL DEFAULT 0;

DROP TABLE IF EXISTS track_vectors;

CREATE VIRTUAL TABLE track_vectors USING vec0(
    track_id  TEXT PRIMARY KEY,
    embedding FLOAT[22]
);
