-- 0003_audio_feature_details.sql — extra DSP detail columns.
--
-- 0001 kept track_audio_features deliberately small. The Rust analyzer exposes
-- more than that (confidences, raw spectral measurements), and the vibe engine
-- wants them for similarity ranking, so they get their own migration rather
-- than being stuffed into JSON.

ALTER TABLE track_audio_features ADD COLUMN bpm_confidence REAL;
ALTER TABLE track_audio_features ADD COLUMN key_index INTEGER;      -- 0..11, 0 = C
ALTER TABLE track_audio_features ADD COLUMN key_is_minor INTEGER;   -- 1 = minor
ALTER TABLE track_audio_features ADD COLUMN spectral_centroid REAL; -- Hz
ALTER TABLE track_audio_features ADD COLUMN spectral_rolloff REAL;  -- Hz
ALTER TABLE track_audio_features ADD COLUMN zcr REAL;               -- crossings per sample
ALTER TABLE track_audio_features ADD COLUMN peak REAL;              -- absolute peak 0..1

CREATE INDEX idx_audio_features_bpm ON track_audio_features(bpm);
CREATE INDEX idx_audio_features_key ON track_audio_features(musical_key);
CREATE INDEX idx_audio_features_energy ON track_audio_features(energy);
