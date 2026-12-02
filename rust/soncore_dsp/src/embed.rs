//! CLAP audio embeddings (Milestone 3).
//!
//! Pipeline, faithful to HuggingFace's `ClapFeatureExtractor` with
//! `truncation="rand_trunc"`:
//!
//!   decode 10 s @ 48 kHz mono
//!     -> reflect-pad 512, periodic Hann, FFT 1024 / hop 480
//!     -> power spectrum (513 bins) x 64 Slaney mel filters (50 Hz .. 14 kHz)
//!     -> 10*log10(max(x, 1e-10))            (i.e. power_to_db, reference 1.0)
//!     -> [1, 1, 1001, 64] into the ONNX audio tower
//!     -> 512-d embedding, L2 normalised
//!
//! No mean/std standardisation: the `rand_trunc` path in the reference
//! implementation does not apply any. Getting this wrong silently produces
//! plausible-looking but meaningless vectors, so the constants here are
//! cross-checked against the reference (see `docs/DEVELOPMENT.md`).

use std::sync::OnceLock;

use ort::session::Session;
use ort::value::Tensor;
use rustfft::num_complex::Complex64;
use rustfft::FftPlanner;
use tokenizers::{PaddingParams, PaddingStrategy, Tokenizer};

use crate::decoder::EMBED_WINDOW_SAMPLES;

/// Embedding width of the CLAP audio tower.
pub const DIM: usize = 512;

const SR: usize = 48_000;
const N_FFT: usize = 1024;
const HOP: usize = 480;
const N_MELS: usize = 64;
const N_BINS: usize = N_FFT / 2 + 1;
/// Frames produced for a 10 s window with center padding:
/// 1 + 480000 / 480.
const FRAMES: usize = EMBED_WINDOW_SAMPLES / HOP + 1;
const PAD: usize = N_FFT / 2;

/// Windows are taken at these offsets (seconds). Deterministic, so rescanning
/// a track produces the same embedding: 30 s of intro is skipped, then the body
/// and the outro are sampled. Files shorter than an offset simply omit it.
const WINDOW_STARTS: [u32; 3] = [30, 75, 120];

/// Number of successful windows that produced an embedding.
pub struct Embedding {
    pub values: Vec<f32>,
    pub windows: usize,
}

pub struct Embedder {
    // ONNX Runtime allows exactly one Environment per process; sessions borrow
    // it, so it is created once and leaked.
    _env: &'static ort::environment::Environment,
    // Audio tower. None for a text-only embedder, which exists so prompt
    // embedding never queues behind a background audio inference.
    session: Option<Session>,
    model: String,
    text: Option<TextModel>,
}

/// CLAP text tower: prompt -> 512-d vector in the same space as the audio
/// embeddings, which is what makes zero-shot semantic search possible.
struct TextModel {
    session: Session,
    tokenizer: Tokenizer,
    wants_mask: bool,
    model: String,
}

/// shared_env creates the process-wide ONNX Runtime environment.
///
/// `ort` refuses a second environment ("only one environment is allowed per
/// process"), which matters now that audio and text use separate handles.
fn shared_env() -> Result<&'static ort::environment::Environment, String> {
    static ENV: OnceLock<&'static ort::environment::Environment> = OnceLock::new();
    if let Some(env) = ENV.get() {
        return Ok(*env);
    }
    let env = ort::init()
        .with_name("soncore")
        .build()
        .map_err(|e| format!("onnxruntime init: {e}"))?;
    let leaked: &'static ort::environment::Environment = Box::leak(Box::new(env));
    let _ = ENV.set(leaked);
    Ok(leaked)
}

impl Embedder {
    pub fn new(model_path: &str) -> Result<Self, String> {
        let env = shared_env()?;
        let session = Session::builder(env)
            .map_err(|e| format!("onnxruntime session: {e}"))?
            .with_intra_threads(2)
            .map_err(|e| format!("onnxruntime threads: {e}"))?
            .with_inter_threads(1)
            .map_err(|e| format!("onnxruntime threads: {e}"))?
            .commit_from_file(model_path)
            .map_err(|e| format!("load model {model_path}: {e}"))?;

        Ok(Self {
            _env: env,
            session: Some(session),
            model: model_path.to_string(),
            text: None,
        })
    }

    /// Builds a text-only embedder (no audio tower).
    ///
    /// Prompt embedding is interactive; audio embedding is background. Sharing
    /// one ONNX session would make a prompt wait behind a ~1 s audio pass, so
    /// they get separate handles and separate Go mutexes.
    pub fn new_text(model_path: &str, tokenizer_path: &str) -> Result<Self, String> {
        let env = shared_env()?;

        let mut embedder = Self {
            _env: env,
            session: None,
            model: String::new(),
            text: None,
        };
        embedder.load_text(model_path, tokenizer_path)?;
        Ok(embedder)
    }

    /// Loads the text tower and tokenizer. Optional: without it the server
    /// still does acoustic and metadata retrieval.
    pub fn load_text(&mut self, model_path: &str, tokenizer_path: &str) -> Result<(), String> {
        // CLAP uses RoBERTa's vocabulary and trains/pads to 77 tokens.
        const TEXT_LEN: usize = 77;
        let mut tokenizer = Tokenizer::from_file(tokenizer_path)
            .map_err(|e| format!("load tokenizer {tokenizer_path}: {e}"))?;
        tokenizer.with_padding(Some(PaddingParams {
            strategy: PaddingStrategy::Fixed(TEXT_LEN),
            pad_id: 1,
            pad_type_id: 0,
            pad_token: "<pad>".to_string(),
            ..Default::default()
        }));
        tokenizer
            .with_truncation(Some(tokenizers::TruncationParams {
                max_length: TEXT_LEN,
                ..Default::default()
            }))
            .map_err(|e| format!("tokenizer truncation: {e}"))?;

        let session = {
            let mut builder = Session::builder(self._env)
                .map_err(|e| format!("onnxruntime session: {e}"))?
                .with_intra_threads(1)
                .map_err(|e| format!("onnxruntime threads: {e}"))?;
            builder
                .commit_from_file(model_path)
                .map_err(|e| format!("load text model {model_path}: {e}"))?
        };

        let wants_mask = session
            .inputs()
            .iter()
            .any(|i| i.name() == "attention_mask");
        if !session.inputs().iter().any(|i| i.name() == "input_ids") {
            return Err("text model has no input_ids input".to_string());
        }

        self.text = Some(TextModel {
            session,
            tokenizer,
            wants_mask,
            model: model_path.to_string(),
        });
        Ok(())
    }

    /// True when a text tower is loaded.
    pub fn has_text(&self) -> bool {
        self.text.is_some()
    }

    pub fn text_model(&self) -> &str {
        self.text.as_ref().map(|t| t.model.as_str()).unwrap_or("")
    }

    /// Embeds a prompt into the CLAP shared space (unit length).
    pub fn embed_text(&mut self, text: &str) -> Result<Vec<f32>, String> {
        let tm = self
            .text
            .as_mut()
            .ok_or_else(|| "text model not loaded".to_string())?;

        let encoding = tm
            .tokenizer
            .encode(text, true)
            .map_err(|e| format!("tokenize: {e}"))?;
        let ids: Vec<i64> = encoding.get_ids().iter().map(|v| *v as i64).collect();
        let len = ids.len();
        if len == 0 {
            return Err("tokenizer produced no tokens".to_string());
        }
        let mask: Vec<i64> = encoding
            .get_attention_mask()
            .iter()
            .map(|v| *v as i64)
            .collect();

        let input = Tensor::from_array(([1usize, len], ids))
            .map_err(|e| format!("build input tensor: {e}"))?;
        let outputs = if tm.wants_mask {
            let attention = Tensor::from_array(([1usize, len], mask))
                .map_err(|e| format!("build mask tensor: {e}"))?;
            tm.session
                .run(ort::inputs!["input_ids" => input, "attention_mask" => attention])
                .map_err(|e| format!("text inference: {e}"))?
        } else {
            tm.session
                .run(ort::inputs!["input_ids" => input])
                .map_err(|e| format!("text inference: {e}"))?
        };

        // Single output in every CLAP text export we have seen.
        let (_, value) = outputs
            .iter()
            .next()
            .ok_or_else(|| "text model returned no output".to_string())?;
        let (shape, data) = value
            .try_extract_tensor::<f32>()
            .map_err(|e| format!("extract text embedding: {e}"))?;
        let total: usize = shape.iter().map(|d| *d as usize).product();
        if total != DIM {
            return Err(format!(
                "text model returned {total} values (shape {shape:?}), expected {DIM}"
            ));
        }

        let mut out = data.to_vec();
        let norm = l2(&out);
        if norm <= 1e-9 {
            return Err("degenerate text embedding".to_string());
        }
        for v in out.iter_mut() {
            *v = (*v as f64 / norm) as f32;
        }
        Ok(out)
    }

    pub fn model(&self) -> &str {
        &self.model
    }

    /// Embeds one audio file by averaging the L2-normalised embeddings of its
    /// sampled windows.
    pub fn embed_file(&mut self, path: &str) -> Result<Embedding, String> {
        if self.session.is_none() {
            return Err("audio model not loaded in this embedder".to_string());
        }
        let windows = crate::decoder::decode_windows(path, &WINDOW_STARTS)?;

        let mut acc = vec![0f64; DIM];
        let mut used = 0usize;
        for window in windows.iter() {
            let features = log_mel(window);
            let raw = self.run(&features)?;
            let norm = l2(&raw);
            if norm <= 1e-9 {
                continue;
            }
            for (a, v) in acc.iter_mut().zip(raw.iter()) {
                *a += (*v as f64) / norm;
            }
            used += 1;
        }
        if used == 0 {
            return Err("no usable audio window".to_string());
        }

        let mut out: Vec<f32> = acc.iter().map(|v| (v / used as f64) as f32).collect();
        let norm = l2(&out);
        if norm <= 1e-9 {
            return Err("degenerate embedding".to_string());
        }
        for v in out.iter_mut() {
            *v = (*v as f64 / norm) as f32;
        }
        Ok(Embedding {
            values: out,
            windows: used,
        })
    }

    fn run(&mut self, features: &[f32]) -> Result<Vec<f32>, String> {
        debug_assert_eq!(features.len(), FRAMES * N_MELS);
        let input = Tensor::from_array(([1usize, 1, FRAMES, N_MELS], features.to_vec()))
            .map_err(|e| format!("build input tensor: {e}"))?;

        let session = self
            .session
            .as_mut()
            .ok_or_else(|| "audio model not loaded".to_string())?;
        let outputs = session
            .run(ort::inputs!["input_features" => input])
            .map_err(|e| format!("inference: {e}"))?;

        let value = outputs
            .get("audio_embeds")
            .ok_or_else(|| "model has no audio_embeds output".to_string())?;
        let (shape, data) = value
            .try_extract_tensor::<f32>()
            .map_err(|e| format!("extract embedding: {e}"))?;

        let total: usize = shape.iter().map(|d| *d as usize).product();
        if total != DIM {
            return Err(format!(
                "model returned {total} values (shape {shape:?}), expected {DIM}"
            ));
        }
        Ok(data.to_vec())
    }
}

fn l2(v: &[f32]) -> f64 {
    v.iter()
        .map(|x| (*x as f64) * (*x as f64))
        .sum::<f64>()
        .sqrt()
}

/// Log-mel features for one 10 s window, laid out [frame][mel].
pub fn log_mel(wave: &[f32]) -> Vec<f32> {
    // repeatpad: tile short input, then zero-pad to exactly 10 s.
    let mut audio = vec![0f32; EMBED_WINDOW_SAMPLES];
    if !wave.is_empty() {
        for (i, slot) in audio.iter_mut().enumerate() {
            *slot = wave[i % wave.len()];
        }
    }

    // center=True, pad_mode="reflect".
    let mut padded = vec![0f32; EMBED_WINDOW_SAMPLES + 2 * PAD];
    padded[PAD..PAD + EMBED_WINDOW_SAMPLES].copy_from_slice(&audio);
    for j in 0..PAD {
        padded[j] = audio[PAD - j];
        padded[PAD + EMBED_WINDOW_SAMPLES + j] = audio[EMBED_WINDOW_SAMPLES - 2 - j];
    }

    // Periodic Hann, matching `window_function(n, "hann")`.
    let mut window = vec![0f64; N_FFT];
    for (n, w) in window.iter_mut().enumerate() {
        *w = 0.5 - 0.5 * ((2.0 * std::f64::consts::PI * n as f64) / N_FFT as f64).cos();
    }

    // f64 throughout the STFT on purpose. With f32 the roundoff floor lands
    // around -53 dB relative to the peak, which is *above* the true energy of
    // the top mel bands for typical music — eight of the 64 bands would be
    // dominated by arithmetic noise. The reference implementation computes in
    // float64 and floors at -100 dB.
    let mut planner = FftPlanner::<f64>::new();
    let fft = planner.plan_fft_forward(N_FFT);
    let mut buf = vec![Complex64::new(0.0, 0.0); N_FFT];
    let mut power = vec![0f64; N_BINS];

    let filters = mel_filters();
    let mut out = vec![0f32; FRAMES * N_MELS];

    for frame in 0..FRAMES {
        let start = frame * HOP;
        for i in 0..N_FFT {
            buf[i] = Complex64::new(padded[start + i] as f64 * window[i], 0.0);
        }
        fft.process(&mut buf);

        for (k, p) in power.iter_mut().enumerate() {
            let c = buf[k];
            *p = c.re * c.re + c.im * c.im;
        }

        let row = &mut out[frame * N_MELS..(frame + 1) * N_MELS];
        for (m, slot) in row.iter_mut().enumerate() {
            let f = &filters[m * N_BINS..(m + 1) * N_BINS];
            let mut energy = 0f64;
            for (a, b) in f.iter().zip(power.iter()) {
                energy += a * b;
            }
            // power_to_db(mel, reference=1.0, min_value=1e-10)
            *slot = (10.0 * energy.max(1e-10).log10()) as f32;
        }
    }
    out
}

/// Slaney mel filterbank (64 x 513), 50 Hz .. 14 kHz, librosa-style.
fn mel_filters() -> &'static [f64] {
    static FILTERS: OnceLock<Vec<f64>> = OnceLock::new();
    FILTERS.get_or_init(|| {
        const F_MIN: f64 = 50.0;
        const F_MAX: f64 = 14_000.0;

        let mel_min = hz_to_mel(F_MIN);
        let mel_max = hz_to_mel(F_MAX);
        let n = N_MELS + 2;
        let mut hz = Vec::with_capacity(n);
        for i in 0..n {
            let mel = mel_min + (mel_max - mel_min) * i as f64 / (n - 1) as f64;
            hz.push(mel_to_hz(mel));
        }

        let mut filters = vec![0f64; N_MELS * N_BINS];
        let bin_hz = SR as f64 / N_FFT as f64;
        for m in 0..N_MELS {
            let (lower, center, upper) = (hz[m], hz[m + 1], hz[m + 2]);
            // Slaney normalisation: unit area per filter.
            let norm = 2.0 / (upper - lower);
            for k in 0..N_BINS {
                let f = k as f64 * bin_hz;
                let v = if f >= lower && f <= center && center > lower {
                    (f - lower) / (center - lower)
                } else if f > center && f <= upper && upper > center {
                    (upper - f) / (upper - center)
                } else {
                    0.0
                };
                filters[m * N_BINS + k] = v * norm;
            }
        }
        filters
    })
}

/// Slaney mel scale, as used by librosa and torchaudio.
fn hz_to_mel(f: f64) -> f64 {
    const F_SP: f64 = 200.0;
    const MIN_LOG_HZ: f64 = 1_000.0;
    const MIN_LOG_MEL: f64 = MIN_LOG_HZ / F_SP;
    let logstep = (6.4f64).ln() / 27.0;
    if f >= MIN_LOG_HZ {
        MIN_LOG_MEL + (f / MIN_LOG_HZ).ln() / logstep
    } else {
        f / F_SP
    }
}

fn mel_to_hz(mel: f64) -> f64 {
    const F_SP: f64 = 200.0;
    const MIN_LOG_HZ: f64 = 1_000.0;
    const MIN_LOG_MEL: f64 = MIN_LOG_HZ / F_SP;
    let logstep = (6.4f64).ln() / 27.0;
    if mel >= MIN_LOG_MEL {
        MIN_LOG_HZ * ((mel - MIN_LOG_MEL) * logstep).exp()
    } else {
        F_SP * mel
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tone(freq: f32, amp: f32) -> Vec<f32> {
        (0..EMBED_WINDOW_SAMPLES)
            .map(|i| (2.0 * std::f32::consts::PI * freq * i as f32 / SR as f32).sin() * amp)
            .collect()
    }

    fn peak_mel(features: &[f32]) -> usize {
        // Average each mel band across frames, then take the argmax.
        let mut acc = vec![0f32; N_MELS];
        for frame in 0..FRAMES {
            for m in 0..N_MELS {
                acc[m] += features[frame * N_MELS + m];
            }
        }
        acc.iter()
            .enumerate()
            .max_by(|a, b| a.1.partial_cmp(b.1).unwrap())
            .map(|(i, _)| i)
            .unwrap()
    }

    #[test]
    fn mel_shape_and_finiteness() {
        let f = log_mel(&tone(1000.0, 0.5));
        assert_eq!(f.len(), FRAMES * N_MELS);
        assert!(f.iter().all(|v| v.is_finite()));
    }

    #[test]
    fn mel_peak_tracks_frequency() {
        let low = peak_mel(&log_mel(&tone(220.0, 0.5)));
        let mid = peak_mel(&log_mel(&tone(1000.0, 0.5)));
        let high = peak_mel(&log_mel(&tone(6000.0, 0.5)));
        assert!(low < mid, "220 Hz peaked at {low}, 1 kHz at {mid}");
        assert!(mid < high, "1 kHz peaked at {mid}, 6 kHz at {high}");
        assert_eq!(mid, expected_mel_bin(1000.0), "1 kHz bin");
    }

    /// Independent check of the mel band for a frequency.
    fn expected_mel_bin(freq: f64) -> usize {
        let mel_min = hz_to_mel(50.0);
        let mel_max = hz_to_mel(14_000.0);
        let mut best = 0;
        let mut best_err = f64::MAX;
        for m in 0..N_MELS {
            let a = mel_min + (mel_max - mel_min) * m as f64 / (N_MELS + 1) as f64;
            let b = mel_min + (mel_max - mel_min) * (m + 1) as f64 / (N_MELS + 1) as f64;
            let center = mel_to_hz((a + b) / 2.0);
            let err = (center - freq).abs();
            if err < best_err {
                best_err = err;
                best = m;
            }
        }
        best
    }

    #[test]
    fn loudness_only_shifts_offset() {
        // dB is logarithmic: doubling amplitude adds ~6 dB uniformly.
        let a = log_mel(&tone(1000.0, 0.25));
        let b = log_mel(&tone(1000.0, 0.5));
        let diff = b[100] - a[100];
        assert!((diff - 6.02).abs() < 0.2, "dB offset {diff}");
    }

    #[test]
    fn short_input_is_repeat_padded() {
        let short = tone(440.0, 0.3)[..SR / 2].to_vec();
        let f = log_mel(&short);
        assert_eq!(f.len(), FRAMES * N_MELS);
        assert!(f.iter().all(|v| v.is_finite()));
    }
}
