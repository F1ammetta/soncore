//! Timbre / rhythm / tonality feature extraction.
//!
//! One STFT pass over the 11,025 Hz mono signal feeds every feature:
//!   * spectral-flux onset envelope -> autocorrelation tempo estimate
//!   * chroma vector              -> Krumhansl-Schmuckler key estimate
//!   * spectral shape             -> centroid, rolloff, band ratios
//!
//! Everything is deterministic and allocation-light. The FFT plan is rebuilt
//! per call on purpose: analysis runs on a worker pool, not in a hot loop, and
//! sharing a plan would require a mutex.

use rustfft::num_complex::{Complex32, Complex64};
use rustfft::FftPlanner;

use crate::decoder::Decoded;

const FRAME: usize = 1024;
const HOP: usize = 256;
const BINS: usize = FRAME / 2;

/// Krumhansl-Kessler major profile (index 0 = tonic).
const MAJOR_PROFILE: [f64; 12] = [
    6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88,
];
/// Krumhansl-Kessler minor profile (index 0 = tonic).
const MINOR_PROFILE: [f64; 12] = [
    6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17,
];

/// Octave-band edges (Hz) used for the timbre descriptor. The bands are
/// relative: they are normalised to sum to 1, so they describe spectral shape
/// independently of loudness — which is exactly what separates a guitar-driven
/// rock mix from a synth-heavy pop mix, where loudness and energy are equal.
const BAND_EDGES: [f64; 9] = [
    40.0, 80.0, 160.0, 320.0, 640.0, 1_280.0, 2_560.0, 5_120.0, 6_000.0,
];
/// Number of bands in `Features::band_shares`.
pub const BAND_COUNT: usize = 8;

#[derive(Default)]
pub struct Features {
    pub bpm: f32,
    pub bpm_confidence: f32,
    pub key_index: i32,
    pub key_is_minor: bool,
    pub key_confidence: f32,
    pub dynamic_range: f32,
    pub energy: f32,
    pub brightness: f32,
    pub acousticness: f32,
    pub vocal_presence: f32,
    pub spectral_centroid: f32,
    pub spectral_rolloff: f32,
    pub zcr: f32,
    /// Relative energy per octave band, summing to ~1.
    pub band_shares: [f32; BAND_COUNT],
}

pub fn extract(dec: &Decoded) -> Features {
    // Integrated loudness -> energy. -24 LUFS maps to 0, 0 LUFS maps to 1.
    let mut f = Features {
        energy: ((dec.lufs + 24.0) / 24.0).clamp(0.0, 1.0),
        ..Default::default()
    };

    let samples = &dec.mono;
    if samples.len() < FRAME * 2 {
        return f;
    }

    let sr = dec.mono_rate.max(1) as f64;
    f.zcr = zero_crossing_rate(samples);
    f.dynamic_range = dynamic_range(samples);

    let n_frames = (samples.len() - FRAME) / HOP + 1;
    let mut planner = FftPlanner::<f32>::new();
    let fft = planner.plan_fft_forward(FRAME);

    let mut window = [0f32; FRAME];
    for (i, w) in window.iter_mut().enumerate() {
        *w = 0.5 - 0.5 * ((2.0 * std::f32::consts::PI * i as f32) / (FRAME - 1) as f32).cos();
    }

    let mut buf = [Complex32::new(0.0, 0.0); FRAME];
    let mut mag = [0f32; BINS];
    let mut prev_mag = [0f32; BINS];
    let mut flux: Vec<f32> = Vec::with_capacity(n_frames);

    let mut centroid_sum = 0f64;
    let mut rolloff_sum = 0f64;
    let mut shaped_frames = 0u64;
    let mut band_vocal = 0f64;
    let mut band_high = 0f64;
    let mut band_total = 0f64;
    let mut chroma = [0f64; 12];
    let mut band_energy = [0f64; BAND_COUNT];

    let hz_per_bin = sr / FRAME as f64;

    // Precompute bin -> octave band once; the inner loop runs per frame.
    let mut bin_band = [usize::MAX; BINS];
    for (k, slot) in bin_band.iter_mut().enumerate().skip(1) {
        let freq = k as f64 * hz_per_bin;
        if freq < BAND_EDGES[0] || freq >= BAND_EDGES[BAND_COUNT] {
            continue;
        }
        for b in 0..BAND_COUNT {
            if freq >= BAND_EDGES[b] && freq < BAND_EDGES[b + 1] {
                *slot = b;
                break;
            }
        }
    }

    for fi in 0..n_frames {
        let off = fi * HOP;
        for i in 0..FRAME {
            buf[i] = Complex32::new(samples[off + i] * window[i], 0.0);
        }
        fft.process(&mut buf);

        let mut total_mag = 0f64;
        for k in 1..BINS {
            let m = buf[k].norm() as f64;
            mag[k] = m as f32;
            total_mag += m;
        }
        mag[0] = 0.0;

        // Spectral flux on the raw magnitude spectrum. Rectification keeps
        // note onsets and discards decays, which is what tempo tracking wants.
        let mut frame_flux = 0f64;
        for (m, p) in mag[1..].iter().zip(&prev_mag[1..]) {
            let d = m - p;
            if d > 0.0 {
                frame_flux += d as f64;
            }
        }
        flux.push(frame_flux as f32);
        prev_mag.copy_from_slice(&mag);

        if total_mag <= 1e-9 {
            continue;
        }

        let mut centroid_num = 0f64;
        for (k, &m_raw) in mag.iter().enumerate().skip(1) {
            let freq = k as f64 * hz_per_bin;
            let m = m_raw as f64;

            centroid_num += freq * m;
            band_total += m;
            if (300.0..=3_400.0).contains(&freq) {
                band_vocal += m;
            }
            if freq >= 4_000.0 {
                band_high += m;
            }
            if (65.0..=2_000.0).contains(&freq) {
                let midi = 69.0 + 12.0 * (freq / 440.0).log2();
                let pc = (midi.round() as i32).rem_euclid(12) as usize;
                chroma[pc] += m;
            }
            let band = bin_band[k];
            if band != usize::MAX {
                band_energy[band] += m;
            }
        }

        centroid_sum += centroid_num / total_mag;

        // 85% spectral rolloff.
        let target = total_mag * 0.85;
        let mut acc = 0f64;
        let mut roll = sr / 2.0;
        for (k, &m) in mag.iter().enumerate().skip(1) {
            acc += m as f64;
            if acc >= target {
                roll = k as f64 * hz_per_bin;
                break;
            }
        }
        rolloff_sum += roll;
        shaped_frames += 1;
    }

    if shaped_frames > 0 {
        let n = shaped_frames as f64;
        f.spectral_centroid = (centroid_sum / n) as f32;
        f.spectral_rolloff = (rolloff_sum / n) as f32;
    }
    if band_total > 1e-9 {
        f.vocal_presence = (band_vocal / band_total).clamp(0.0, 1.0) as f32;
    }

    // Relative octave-band distribution: timbre shape, loudness-invariant.
    let band_sum: f64 = band_energy.iter().sum();
    if band_sum > 1e-9 {
        for (i, e) in band_energy.iter().enumerate() {
            f.band_shares[i] = (e / band_sum) as f32;
        }
    }

    // Log-normalised brightness: 50 Hz -> 0, 8 kHz -> 1.
    let centroid = f.spectral_centroid.max(50.0);
    f.brightness = ((centroid / 50.0).log2() / (8_000.0f32 / 50.0).log2()).clamp(0.0, 1.0);

    // Acousticness heuristic: little high-frequency energy, dark timbre and a
    // wide dynamic range all correlate with acoustic recordings.
    let high_share = if band_total > 1e-9 {
        (band_high / band_total) as f32
    } else {
        0.0
    };
    f.acousticness = (0.45 * (1.0 - (high_share * 4.0).min(1.0))
        + 0.35 * (1.0 - f.brightness)
        + 0.20 * (f.dynamic_range / 20.0).clamp(0.0, 1.0))
    .clamp(0.0, 1.0);

    let (bpm, bpm_conf) = estimate_bpm(&flux, sr / HOP as f64);
    f.bpm = bpm;
    f.bpm_confidence = bpm_conf;

    let (key_index, key_is_minor, key_conf) = estimate_key(&chroma);
    f.key_index = key_index;
    f.key_is_minor = key_is_minor;
    f.key_confidence = key_conf;

    f
}

fn zero_crossing_rate(samples: &[f32]) -> f32 {
    if samples.len() < 2 {
        return 0.0;
    }
    let mut crossings = 0u64;
    let mut prev_positive = samples[0] >= 0.0;
    for &s in &samples[1..] {
        let positive = s >= 0.0;
        if positive != prev_positive {
            crossings += 1;
        }
        prev_positive = positive;
    }
    crossings as f32 / (samples.len() - 1) as f32
}

fn dynamic_range(samples: &[f32]) -> f32 {
    const N: usize = 1024;
    const HOP_D: usize = 512;
    if samples.len() < N {
        return 0.0;
    }

    let mut dbs: Vec<f32> = Vec::with_capacity(samples.len() / HOP_D + 1);
    let mut off = 0;
    while off + N <= samples.len() {
        let mut sum = 0f64;
        for &s in &samples[off..off + N] {
            sum += (s as f64) * (s as f64);
        }
        let rms = (sum / N as f64).sqrt();
        dbs.push((20.0 * (rms + 1e-9).log10()) as f32);
        off += HOP_D;
    }
    if dbs.len() < 2 {
        return 0.0;
    }
    dbs.sort_by(|a, b| a.partial_cmp(b).unwrap_or(std::cmp::Ordering::Equal));
    let pick = |q: f32| {
        let idx = (((dbs.len() - 1) as f32) * q).round() as usize;
        dbs[idx.min(dbs.len() - 1)]
    };
    (pick(0.95) - pick(0.10)).max(0.0)
}

/// Tempo estimate from the spectral-flux envelope, via a zero-padded
/// tempogram.
///
/// Why not plain autocorrelation: at ~43 envelope frames per second, a 120 BPM
/// beat has a period of 21.53 frames. The 1x autocorrelation peak falls between
/// samples while the 2x peak lands near-integer, so "strongest lag" reports 60
/// BPM. Zero-padding the FFT of the envelope gives a frequency resolution of
/// ~0.001 Hz, which measures the tempo directly and does not need octave
/// folding (the old code doubled anything under 70 BPM, turning a correct 67
/// into a wrong 134).
fn estimate_bpm(flux: &[f32], fps: f64) -> (f32, f32) {
    const MIN_BPM: f64 = 40.0;
    const MAX_BPM: f64 = 210.0;

    if flux.len() < 16 || fps <= 0.0 {
        return (0.0, 0.0);
    }

    let n = flux.len();
    let mean = flux.iter().map(|v| *v as f64).sum::<f64>() / n as f64;

    // Zero-pad to at least twice the length: sub-bin tempo precision.
    let m = (2 * n).next_power_of_two();
    let mut buf = vec![Complex64::new(0.0, 0.0); m];
    for (i, v) in flux.iter().enumerate() {
        // Hann over the envelope itself, so the track's start/end do not leak.
        let w = 0.5 - 0.5 * ((2.0 * std::f64::consts::PI * i as f64) / (n - 1) as f64).cos();
        buf[i] = Complex64::new((*v as f64 - mean) * w, 0.0);
    }

    let mut planner = FftPlanner::<f64>::new();
    planner.plan_fft_forward(m).process(&mut buf);

    let mag: Vec<f64> = buf.iter().map(|c| c.norm()).collect();

    // BPM of bin k = k * 60 * fps / m.
    let k_of = |bpm: f64| -> usize { ((bpm * m as f64) / (60.0 * fps)).round() as usize };
    let kmin = k_of(MIN_BPM).max(1);
    let kmax = k_of(MAX_BPM).min(m / 2 - 1);
    if kmax <= kmin + 2 {
        return (0.0, 0.0);
    }

    let mut best_k = 0usize;
    let mut best = 0.0f64;
    for k in kmin..=kmax {
        if mag[k] >= mag[k - 1] && mag[k] >= mag[k + 1] && mag[k] > best {
            best_k = k;
            best = mag[k];
        }
    }
    if best_k == 0 || best <= 0.0 {
        return (0.0, 0.0);
    }

    // Parabolic refinement on the magnitude peak: sub-bin accuracy.
    let (a, b, c) = (mag[best_k - 1], mag[best_k], mag[best_k + 1]);
    let denom = a - 2.0 * b + c;
    let mut delta = 0.0f64;
    if denom.abs() > 1e-12 {
        let d = 0.5 * (a - c) / denom;
        if d.abs() < 1.0 {
            delta = d;
        }
    }
    let bin = best_k as f64 + delta;
    let bpm = bin * 60.0 * fps / m as f64;

    // Confidence: how far the peak stands above the average of the band. A
    // clear pulse scores near 1, a flat (beatless) spectrum near 0.
    let band_mean = (kmin..=kmax).map(|k| mag[k]).sum::<f64>() / (kmax - kmin + 1) as f64;
    let confidence = if best + band_mean > 0.0 {
        ((best - band_mean) / (best + band_mean)).clamp(0.0, 1.0)
    } else {
        0.0
    };

    (bpm as f32, confidence as f32)
}

/// Krumhansl-Schmuckler key finding on a normalised chroma vector.
fn estimate_key(chroma: &[f64; 12]) -> (i32, bool, f32) {
    let sum: f64 = chroma.iter().sum();
    if sum <= 1e-12 {
        return (0, false, 0.0);
    }
    let normalised: [f64; 12] = {
        let mut out = [0f64; 12];
        for i in 0..12 {
            out[i] = chroma[i] / sum;
        }
        out
    };

    let mut best_r = f64::NEG_INFINITY;
    let mut second_r = f64::NEG_INFINITY;
    let mut best_tonic = 0usize;
    let mut best_minor = false;

    for tonic in 0..12 {
        for &minor in &[false, true] {
            let profile = if minor {
                &MINOR_PROFILE
            } else {
                &MAJOR_PROFILE
            };
            let mut rotated = [0f64; 12];
            for pc in 0..12 {
                rotated[pc] = profile[(pc + 12 - tonic) % 12];
            }
            let r = pearson(&normalised, &rotated);
            if r > best_r {
                second_r = best_r;
                best_r = r;
                best_tonic = tonic;
                best_minor = minor;
            } else if r > second_r {
                second_r = r;
            }
        }
    }

    let confidence = best_r.clamp(0.0, 1.0) as f32;
    let _ = second_r;
    (best_tonic as i32, best_minor, confidence)
}

fn pearson(a: &[f64], b: &[f64]) -> f64 {
    let n = a.len() as f64;
    let ma = a.iter().sum::<f64>() / n;
    let mb = b.iter().sum::<f64>() / n;
    let mut num = 0f64;
    let mut da = 0f64;
    let mut db = 0f64;
    for i in 0..a.len() {
        let x = a[i] - ma;
        let y = b[i] - mb;
        num += x * y;
        da += x * x;
        db += y * y;
    }
    if da <= 1e-12 || db <= 1e-12 {
        return 0.0;
    }
    num / (da.sqrt() * db.sqrt())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sine_track(freq: f32, seconds: f32) -> Decoded {
        let rate = 11_025u32;
        let n = (rate as f32 * seconds) as usize;
        let mono: Vec<f32> = (0..n)
            .map(|i| (2.0 * std::f32::consts::PI * freq * i as f32 / rate as f32).sin() * 0.5)
            .collect();
        Decoded {
            duration_ms: (seconds * 1000.0) as i64,
            sample_rate: 44_100,
            channels: 2,
            peak: 0.5,
            lufs: -14.0,
            mono,
            mono_rate: rate,
        }
    }

    #[test]
    fn silent_input_does_not_panic() {
        let dec = Decoded {
            duration_ms: 0,
            sample_rate: 44_100,
            channels: 2,
            peak: 0.0,
            lufs: -70.0,
            mono: vec![0.0; 44_100],
            mono_rate: 11_025,
        };
        let f = extract(&dec);
        assert_eq!(f.bpm, 0.0);
        assert_eq!(f.zcr, 0.0);
        assert!(f.energy <= 0.01);
    }

    #[test]
    fn short_input_returns_defaults() {
        let dec = Decoded {
            duration_ms: 10,
            sample_rate: 44_100,
            channels: 2,
            peak: 0.1,
            lufs: -20.0,
            mono: vec![0.1; 100],
            mono_rate: 11_025,
        };
        let f = extract(&dec);
        assert_eq!(f.spectral_centroid, 0.0);
        assert!(f.energy > 0.0);
    }

    #[test]
    fn pure_tone_has_expected_centroid_and_key() {
        // A4 = 440 Hz, which is pitch class 9.
        let dec = sine_track(440.0, 4.0);
        let f = extract(&dec);
        assert!(
            (f.spectral_centroid - 440.0).abs() < 60.0,
            "centroid {}",
            f.spectral_centroid
        );
        assert_eq!(f.key_index, 9, "key_index {}", f.key_index);
        assert!(f.key_confidence > 0.3, "confidence {}", f.key_confidence);
        assert!(f.energy > 0.3);
    }

    /// A periodic broadband click track: the clearest possible tempo signal.
    fn click_track(bpm: f32, seconds: f32) -> Decoded {
        let rate = 11_025u32;
        let n = (rate as f32 * seconds) as usize;
        let mut mono = vec![0f32; n];
        let period = (60.0 / bpm * rate as f32).round() as usize;
        let mut seed: u32 = 0x00c0_ffee;
        let mut at = 0usize;
        while at < n {
            for k in 0..96 {
                if at + k >= n {
                    break;
                }
                seed = seed.wrapping_mul(1_664_525).wrapping_add(1_013_904_223);
                let noise = (seed >> 8) as f32 / ((1u32 << 24) as f32) - 0.5;
                // Decaying burst so frames have a crisp onset.
                mono[at + k] = noise * 0.9 * (-(k as f32) / 32.0).exp();
            }
            at += period.max(1);
        }
        Decoded {
            duration_ms: (seconds * 1000.0) as i64,
            sample_rate: 44_100,
            channels: 2,
            peak: 0.9,
            lufs: -14.0,
            mono,
            mono_rate: rate,
        }
    }

    #[test]
    fn tempo_is_not_octave_folded() {
        // The regression: 67 BPM used to be doubled to 134 by the old fold.
        for target in [67.0f32, 90.0, 120.0, 150.0, 180.0] {
            let f = extract(&click_track(target, 12.0));
            assert!(
                (f.bpm - target).abs() < 2.0,
                "target {target} BPM measured as {}",
                f.bpm
            );
            assert!(f.bpm_confidence > 0.2, "confidence {}", f.bpm_confidence);
        }
    }

    #[test]
    fn zcr_of_high_tone_exceeds_low_tone() {
        let low = extract(&sine_track(110.0, 2.0));
        let high = extract(&sine_track(3_000.0, 2.0));
        assert!(high.zcr > low.zcr, "{} vs {}", high.zcr, low.zcr);
        assert!(high.spectral_centroid > low.spectral_centroid);
    }

    #[test]
    fn key_profiles_are_rotations_of_themselves() {
        // A chroma vector matching C major should win for tonic 0 major.
        let mut chroma = [0f64; 12];
        chroma.copy_from_slice(&MAJOR_PROFILE);
        let (tonic, minor, _) = estimate_key(&chroma);
        assert_eq!((tonic, minor), (0, false));
    }

    #[test]
    fn band_shares_track_the_dominant_octave() {
        // 440 Hz sits in band index 3 (320..640 Hz).
        let f = extract(&sine_track(440.0, 2.0));
        let sum: f32 = f.band_shares.iter().sum();
        assert!((sum - 1.0).abs() < 1e-4, "bands sum to {sum}");
        let peak = f
            .band_shares
            .iter()
            .enumerate()
            .max_by(|a, b| a.1.partial_cmp(b.1).unwrap())
            .map(|(i, _)| i)
            .unwrap();
        assert_eq!(peak, 3, "shares: {:?}", f.band_shares);

        // 3 kHz sits in band index 6 (2560..5120 Hz).
        let high = extract(&sine_track(3_000.0, 2.0));
        let peak_high = high
            .band_shares
            .iter()
            .enumerate()
            .max_by(|a, b| a.1.partial_cmp(b.1).unwrap())
            .map(|(i, _)| i)
            .unwrap();
        assert_eq!(peak_high, 6, "shares: {:?}", high.band_shares);
    }

    #[test]
    fn band_shares_are_loudness_invariant() {
        let quiet = extract(&sine_track(1_000.0, 2.0));
        let loud = {
            let rate = 11_025u32;
            let n = rate as usize * 2;
            let mono: Vec<f32> = (0..n)
                .map(|i| {
                    (2.0 * std::f32::consts::PI * 1_000.0 * i as f32 / rate as f32).sin() * 0.02
                })
                .collect();
            extract(&Decoded {
                duration_ms: 2_000,
                sample_rate: 44_100,
                channels: 2,
                peak: 0.02,
                lufs: -34.0,
                mono,
                mono_rate: rate,
            })
        };
        for i in 0..BAND_COUNT {
            assert!(
                (quiet.band_shares[i] - loud.band_shares[i]).abs() < 0.02,
                "band {i}: {:?} vs {:?}",
                quiet.band_shares,
                loud.band_shares
            );
        }
    }
}
