//! Audio decoding via symphonia.
//!
//! Responsibilities:
//!   * decode the first audio track of any container symphonia understands
//!     (FLAC, MP3, OGG/Vorbis, Opus, AAC/M4A, WAV, ...)
//!   * measure EBU R128 integrated loudness while streaming
//!   * downmix to mono and linear-resample to 11,025 Hz for the DSP pass
//!   * bound memory: at most `MAX_SECONDS` of audio is ever held
//!
//! Nothing here allocates proportionally to the file size. The mono buffer is
//! capped at `MAX_SECONDS * TARGET_RATE` floats (~26 MB worst case).

use std::io::ErrorKind;

use ebur128::{EbuR128, Mode};
use symphonia::core::audio::SampleBuffer;
use symphonia::core::codecs::{DecoderOptions, CODEC_TYPE_NULL};
use symphonia::core::errors::Error as SymError;
use symphonia::core::formats::FormatOptions;
use symphonia::core::io::MediaSourceStream;
use symphonia::core::meta::MetadataOptions;
use symphonia::core::probe::Hint;

/// Rate the DSP stage works at. 11,025 Hz keeps everything above ~5.5 kHz out
/// of scope, which is fine for BPM, key and timbre features.
pub const TARGET_RATE: u32 = 11_025;

/// Hard cap on analysed duration. Long DJ sets still get useful features and
/// analysis stays bounded.
const MAX_SECONDS: u64 = 600;

pub struct Decoded {
    pub duration_ms: i64,
    pub sample_rate: u32,
    pub channels: u32,
    pub peak: f32,
    /// EBU R128 integrated loudness in LUFS (-70.0 when unmeasurable).
    pub lufs: f32,
    /// Mono, resampled to [`TARGET_RATE`].
    pub mono: Vec<f32>,
    pub mono_rate: u32,
}

pub fn decode(path: &str) -> Result<Decoded, String> {
    let file = std::fs::File::open(path).map_err(|e| format!("open: {e}"))?;
    let mss = MediaSourceStream::new(Box::new(file), Default::default());

    let mut hint = Hint::new();
    if let Some(ext) = std::path::Path::new(path)
        .extension()
        .and_then(|e| e.to_str())
    {
        hint.with_extension(ext);
    }

    let format_opts = FormatOptions {
        enable_gapless: true,
        ..Default::default()
    };
    let probed = symphonia::default::get_probe()
        .format(&hint, mss, &format_opts, &MetadataOptions::default())
        .map_err(|e| format!("unsupported: probe: {e}"))?;
    let mut format = probed.format;

    // Take the first decodable audio track. `default_track` is often right but
    // some containers (e.g. video files) need the explicit codec check.
    let (track_id, codec_params, declared_frames) = {
        let track = format
            .tracks()
            .iter()
            .find(|t| t.codec_params.codec != CODEC_TYPE_NULL)
            .ok_or_else(|| "unsupported: no audio track".to_string())?;
        (
            track.id,
            track.codec_params.clone(),
            track.codec_params.n_frames,
        )
    };

    let fallback_rate = codec_params.sample_rate.unwrap_or(44_100).max(1);
    let fallback_channels = codec_params.channels.map(|c| c.count()).unwrap_or(2).max(1) as u32;

    let mut decoder = symphonia::default::get_codecs()
        .make(&codec_params, &DecoderOptions::default())
        .map_err(|e| format!("unsupported: codec: {e}"))?;

    let mut sample_buf: Option<SampleBuffer<f32>> = None;
    let mut loudness: Option<EbuR128> = None;
    let mut loudness_channels = 1u32;
    let mut resampler: Option<StreamResampler> = None;
    let mut stereo_buf: Vec<f32> = Vec::new();

    let mut sample_rate = fallback_rate;
    let mut channels = fallback_channels;
    let mut native_frames: u64 = 0;
    let mut peak: f32 = 0.0;
    let mut max_frames: u64 = MAX_SECONDS * fallback_rate as u64;

    'outer: loop {
        let packet = match format.next_packet() {
            Ok(p) => p,
            Err(SymError::IoError(ref e)) if e.kind() == ErrorKind::UnexpectedEof => break,
            Err(SymError::IoError(_)) => break,
            Err(SymError::ResetRequired) => break,
            Err(e) => return Err(format!("read packet: {e}")),
        };
        if packet.track_id() != track_id {
            continue;
        }

        let decoded = match decoder.decode(&packet) {
            Ok(d) => d,
            Err(SymError::DecodeError(_)) => continue,
            Err(SymError::IoError(ref e)) if e.kind() == ErrorKind::UnexpectedEof => break,
            Err(SymError::ResetRequired) => break,
            Err(e) => return Err(format!("decode: {e}")),
        };

        let spec = *decoded.spec();
        let frames = decoded.frames();
        if frames == 0 {
            continue;
        }

        if sample_buf.is_none() {
            sample_buf = Some(SampleBuffer::<f32>::new(decoded.capacity() as u64, spec));
            sample_rate = spec.rate.max(1);
            channels = spec.channels.count().max(1) as u32;
            max_frames = MAX_SECONDS * sample_rate as u64;
            loudness_channels = channels.min(2);
            loudness = EbuR128::new(loudness_channels, sample_rate, Mode::I).ok();
            resampler = Some(StreamResampler::new(sample_rate, TARGET_RATE));
        }

        let buf = sample_buf
            .as_mut()
            .expect("sample buffer initialised above");
        buf.copy_interleaved_ref(decoded);
        let samples = buf.samples();
        let ch = channels as usize;
        let needed = frames * ch;
        if samples.len() < needed {
            continue;
        }

        stereo_buf.clear();
        if loudness_channels == 2 {
            stereo_buf.reserve(frames * 2);
        }

        // One pass for peak, loudness input and mono downmix.
        let mut mono_chunk: Vec<f32> = Vec::with_capacity(frames);
        for f in 0..frames {
            let base = f * ch;
            let mut sum = 0f32;
            for c in 0..ch {
                let s = samples[base + c];
                let a = s.abs();
                if a > peak {
                    peak = a;
                }
                sum += s;
            }
            mono_chunk.push(sum / ch as f32);

            if loudness_channels == 2 {
                let l = samples[base];
                let r = if ch >= 2 { samples[base + 1] } else { l };
                stereo_buf.push(l);
                stereo_buf.push(r);
            }
        }

        if let Some(l) = loudness.as_mut() {
            if loudness_channels == 2 {
                let _ = l.add_frames_f32(&stereo_buf);
            } else {
                let _ = l.add_frames_f32(&mono_chunk);
            }
        }

        if let Some(r) = resampler.as_mut() {
            r.push(&mono_chunk);
        }

        native_frames += frames as u64;
        if native_frames >= max_frames {
            break 'outer;
        }
    }

    if native_frames == 0 {
        // A zero-byte or malformed file will never decode; retrying it every
        // backfill burns CPU forever.
        return Err("unsupported: no audio decoded".to_string());
    }

    let lufs = match loudness.as_mut() {
        Some(l) => l.loudness_global().map(|v| v as f32).unwrap_or(-70.0),
        None => -70.0,
    };

    let mono = resampler.map(|r| r.finish()).unwrap_or_default();

    let duration_ms = match declared_frames {
        Some(n) if n > 0 => (n as i64 * 1000) / sample_rate as i64,
        _ => (native_frames as i64 * 1000) / sample_rate as i64,
    };

    Ok(Decoded {
        duration_ms,
        sample_rate,
        channels,
        peak,
        lufs,
        mono,
        mono_rate: TARGET_RATE,
    })
}

/// Streaming linear resampler.
///
/// Keeps only the handful of input samples needed for the next interpolation
/// step, so memory stays O(step) rather than O(track length).
struct StreamResampler {
    step: f64,
    /// Absolute input-sample position of the next output sample.
    next_pos: f64,
    /// Absolute input-sample index of `buf[0]`.
    base: i64,
    buf: Vec<f32>,
    out: Vec<f32>,
}

impl StreamResampler {
    fn new(in_rate: u32, out_rate: u32) -> Self {
        let step = in_rate.max(1) as f64 / out_rate.max(1) as f64;
        Self {
            step,
            next_pos: 0.0,
            base: 0,
            buf: Vec::with_capacity(8),
            out: Vec::new(),
        }
    }

    fn push(&mut self, chunk: &[f32]) {
        if chunk.is_empty() {
            return;
        }
        self.buf.extend_from_slice(chunk);
        let end = self.base + self.buf.len() as i64;

        loop {
            let i = self.next_pos.floor() as i64;
            // Need i and i+1 present.
            if i + 1 >= end {
                break;
            }
            let frac = (self.next_pos - i as f64) as f32;
            let a = self.buf[(i - self.base) as usize];
            let b = self.buf[(i + 1 - self.base) as usize];
            self.out.push(a + (b - a) * frac);
            self.next_pos += self.step;
        }

        // Drop everything strictly before the next interpolation anchor. The
        // anchor can be past the current buffer end (when a chunk boundary
        // lands mid-step), so `base` must advance by what was actually dropped
        // rather than jump to `keep_from`.
        let keep_from = self.next_pos.floor() as i64;
        if keep_from > self.base {
            let drop = ((keep_from - self.base) as usize).min(self.buf.len());
            self.buf.drain(..drop);
            self.base += drop as i64;
        }
    }

    /// Flush the tail. The final input sample has no successor to interpolate
    /// towards, so it is emitted as-is.
    fn finish(mut self) -> Vec<f32> {
        let end = self.base + self.buf.len() as i64;
        loop {
            let i = self.next_pos.floor() as i64;
            if i >= end {
                break;
            }
            let idx = (i - self.base) as usize;
            let frac = (self.next_pos - i as f64) as f32;
            let a = self.buf[idx];
            let b = if idx + 1 < self.buf.len() {
                self.buf[idx + 1]
            } else {
                a
            };
            self.out.push(a + (b - a) * frac);
            self.next_pos += self.step;
        }
        self.out
    }

    /// Returns the samples produced since the last call, leaving `out` empty.
    /// Used by streaming consumers that must not accumulate a whole track.
    #[cfg(feature = "embed")]
    fn take(&mut self) -> Vec<f32> {
        std::mem::take(&mut self.out)
    }
}

/// Rate CLAP expects.
#[cfg(feature = "embed")]
pub const EMBED_RATE: u32 = 48_000;
/// One CLAP window is 10 s.
#[cfg(feature = "embed")]
pub const EMBED_WINDOW_SAMPLES: usize = EMBED_RATE as usize * 10;

/// Decode fixed-length 48 kHz mono windows from a file.
///
/// Used by the embedding path: CLAP wants 10 s at 48 kHz, and there is no
/// reason to hold a whole track in memory. The caller supplies window start
/// offsets in seconds; windows the file does not reach are omitted.
///
/// This is a second decode pass separate from [`decode`]: analysis and
/// embedding are independent jobs, and fusing them would make the common case
/// (no embedder configured) pay for the embedder.
#[cfg(feature = "embed")]
pub fn decode_windows(path: &str, starts_sec: &[u32]) -> Result<Vec<Vec<f32>>, String> {
    let file = std::fs::File::open(path).map_err(|e| format!("open: {e}"))?;
    let mss = MediaSourceStream::new(Box::new(file), Default::default());

    let mut hint = Hint::new();
    if let Some(ext) = std::path::Path::new(path)
        .extension()
        .and_then(|e| e.to_str())
    {
        hint.with_extension(ext);
    }

    let probed = symphonia::default::get_probe()
        .format(
            &hint,
            mss,
            &FormatOptions {
                enable_gapless: true,
                ..Default::default()
            },
            &MetadataOptions::default(),
        )
        .map_err(|e| format!("unsupported: probe: {e}"))?;
    let mut format = probed.format;

    let (track_id, codec_params) = {
        let track = format
            .tracks()
            .iter()
            .find(|t| t.codec_params.codec != CODEC_TYPE_NULL)
            .ok_or_else(|| "unsupported: no audio track".to_string())?;
        (track.id, track.codec_params.clone())
    };

    let mut decoder = symphonia::default::get_codecs()
        .make(&codec_params, &DecoderOptions::default())
        .map_err(|e| format!("unsupported: codec: {e}"))?;

    let mut sample_buf: Option<SampleBuffer<f32>> = None;
    let mut resampler: Option<StreamResampler> = None;

    let mut captured: Vec<Vec<f32>> = starts_sec
        .iter()
        .map(|_| Vec::with_capacity(EMBED_WINDOW_SAMPLES))
        .collect();
    let mut pos: u64 = 0;
    let mut done = false;

    while !done {
        let packet = match format.next_packet() {
            Ok(p) => p,
            Err(SymError::IoError(_)) | Err(SymError::ResetRequired) => break,
            Err(e) => return Err(format!("read packet: {e}")),
        };
        if packet.track_id() != track_id {
            continue;
        }
        let decoded = match decoder.decode(&packet) {
            Ok(d) => d,
            Err(SymError::DecodeError(_)) => continue,
            Err(SymError::IoError(_)) | Err(SymError::ResetRequired) => break,
            Err(e) => return Err(format!("decode: {e}")),
        };

        let spec = *decoded.spec();
        let frames = decoded.frames();
        if frames == 0 {
            continue;
        }

        if sample_buf.is_none() {
            sample_buf = Some(SampleBuffer::<f32>::new(decoded.capacity() as u64, spec));
            resampler = Some(StreamResampler::new(spec.rate.max(1), EMBED_RATE));
        }

        let buf = sample_buf
            .as_mut()
            .expect("sample buffer initialised above");
        buf.copy_interleaved_ref(decoded);
        let samples = buf.samples();
        let ch = spec.channels.count().max(1);
        if samples.len() < frames * ch {
            continue;
        }

        let mut mono = Vec::with_capacity(frames);
        for f in 0..frames {
            let base = f * ch;
            let mut sum = 0f32;
            for c in 0..ch {
                sum += samples[base + c];
            }
            mono.push(sum / ch as f32);
        }

        let r = resampler.as_mut().expect("resampler initialised above");
        r.push(&mono);
        let produced = r.take();
        capture(&mut captured, starts_sec, pos, &produced);
        pos += produced.len() as u64;

        done = captured.iter().all(|w| w.len() >= EMBED_WINDOW_SAMPLES);
    }

    if !done {
        if let Some(r) = resampler {
            let tail = r.finish();
            capture(&mut captured, starts_sec, pos, &tail);
        }
    }

    captured.retain(|w| !w.is_empty());
    if captured.is_empty() {
        return Err("no audio decoded".to_string());
    }
    Ok(captured)
}

/// Copy the overlap of [pos, pos+chunk) into each window's [start, start+10s).
#[cfg(feature = "embed")]
fn capture(windows: &mut [Vec<f32>], starts_sec: &[u32], pos: u64, chunk: &[f32]) {
    if chunk.is_empty() {
        return;
    }
    let chunk_end = pos + chunk.len() as u64;
    for (i, start) in starts_sec.iter().enumerate() {
        let w = &mut windows[i];
        if w.len() >= EMBED_WINDOW_SAMPLES {
            continue;
        }
        let w_start = *start as u64 * EMBED_RATE as u64;
        let w_end = w_start + EMBED_WINDOW_SAMPLES as u64;
        let from = pos.max(w_start);
        let to = chunk_end.min(w_end);
        if from >= to {
            continue;
        }
        let a = (from - pos) as usize;
        let b = (to - pos) as usize;
        w.extend_from_slice(&chunk[a..b]);
    }
}

#[cfg(test)]
mod tests {
    use super::StreamResampler;

    #[test]
    fn identity_rate_preserves_samples() {
        let mut r = StreamResampler::new(11_025, 11_025);
        r.push(&[0.0, 1.0, 2.0, 3.0, 4.0]);
        let out = r.finish();
        assert_eq!(out.len(), 5);
        for (a, b) in out.iter().zip([0.0, 1.0, 2.0, 3.0, 4.0]) {
            assert!((a - b).abs() < 1e-6);
        }
    }

    #[test]
    fn downsampling_produces_expected_count() {
        // 44.1 kHz -> 11.025 kHz is exactly 4:1.
        let input: Vec<f32> = (0..400).map(|i| i as f32).collect();
        let mut r = StreamResampler::new(44_100, 11_025);
        for chunk in input.chunks(37) {
            r.push(chunk);
        }
        let out = r.finish();
        assert!((out.len() as i64 - 100).abs() <= 1, "got {}", out.len());
        assert!((out[0] - 0.0).abs() < 1e-3);
        assert!((out[50] - 200.0).abs() < 1e-2);
    }

    #[test]
    fn chunk_boundaries_do_not_lose_samples() {
        let input: Vec<f32> = (0..1_000).map(|i| (i as f32).sin()).collect();
        let mut r = StreamResampler::new(44_100, 11_025);
        for chunk in input.chunks(3) {
            r.push(chunk);
        }
        let out = r.finish();
        assert!((out.len() as i64 - 250).abs() <= 1, "got {}", out.len());
    }
}
