//! Soncore DSP compute plane.
//!
//! Design rules:
//!   * Every exported function is synchronous and takes no callbacks.
//!   * The only allocation crossing the boundary is the returned
//!     `SoncoreAnalysis`, freed by `soncore_free_analysis`.
//!   * Panics are caught here so a malformed file can never abort the Go
//!     server.
//!   * No `tokio`, no global mutable state: Go owns all concurrency.

mod decoder;
mod dsp;
mod embedder;

#[cfg(feature = "embed")]
pub mod embed;

use std::ffi::{c_char, c_void, CStr, CString};
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::ptr;

use dsp::BAND_COUNT;

/// Result of one analysis pass. `ok == 0` means `error` is set.
#[repr(C)]
pub struct SoncoreAnalysis {
    pub ok: i32,
    pub error: *mut c_char,

    pub duration_ms: i64,
    pub sample_rate: u32,
    pub channels: u32,

    pub bpm: f32,
    pub bpm_confidence: f32,

    /// Pitch class 0..11 (0 = C).
    pub key_index: i32,
    /// 1 = minor, 0 = major.
    pub key_is_minor: i32,
    pub key_confidence: f32,
    /// Camelot wheel code, e.g. "8A" (NUL-terminated, max 3 chars).
    pub camelot: [c_char; 4],

    /// EBU R128 integrated loudness (LUFS).
    pub lufs_integrated: f32,
    /// p95 - p10 frame RMS in dB.
    pub dynamic_range: f32,
    /// 0..1, derived from loudness.
    pub energy: f32,
    /// 0..1, log-normalised spectral centroid.
    pub brightness: f32,
    /// 0..1 heuristic.
    pub acousticness: f32,
    /// 0..1 heuristic (300 Hz .. 3.4 kHz energy share).
    pub vocal_presence: f32,

    /// Raw spectral centroid in Hz.
    pub spectral_centroid: f32,
    /// 85% spectral rolloff in Hz.
    pub spectral_rolloff: f32,
    /// Mean zero-crossing rate per sample.
    pub zcr: f32,
    /// Absolute peak sample value.
    pub peak: f32,
    /// Relative energy per octave band (40 Hz .. 6 kHz), summing to ~1.
    /// This is the timbre descriptor used by the similarity vector.
    pub band_shares: [f32; BAND_COUNT],
}

impl Default for SoncoreAnalysis {
    fn default() -> Self {
        Self {
            ok: 0,
            error: ptr::null_mut(),
            duration_ms: 0,
            sample_rate: 0,
            channels: 0,
            bpm: 0.0,
            bpm_confidence: 0.0,
            key_index: 0,
            key_is_minor: 0,
            key_confidence: 0.0,
            camelot: [0; 4],
            lufs_integrated: 0.0,
            dynamic_range: 0.0,
            energy: 0.0,
            brightness: 0.0,
            acousticness: 0.0,
            vocal_presence: 0.0,
            spectral_centroid: 0.0,
            spectral_rolloff: 0.0,
            zcr: 0.0,
            peak: 0.0,
            band_shares: [0.0; BAND_COUNT],
        }
    }
}

fn error_result(message: &str) -> SoncoreAnalysis {
    // A NUL inside the message would truncate; sanitise defensively.
    let cleaned: String = message.chars().filter(|c| *c != '\0').collect();
    SoncoreAnalysis {
        ok: 0,
        error: CString::new(cleaned)
            .map(|c| c.into_raw())
            .unwrap_or(ptr::null_mut()),
        ..Default::default()
    }
}

fn analyse(path: &str) -> Result<SoncoreAnalysis, String> {
    let decoded = decoder::decode(path)?;
    let features = dsp::extract(&decoded);

    let mut out = SoncoreAnalysis {
        ok: 1,
        duration_ms: decoded.duration_ms,
        sample_rate: decoded.sample_rate,
        channels: decoded.channels,
        peak: decoded.peak,
        lufs_integrated: decoded.lufs,
        bpm: features.bpm,
        bpm_confidence: features.bpm_confidence,
        key_index: features.key_index,
        key_is_minor: i32::from(features.key_is_minor),
        key_confidence: features.key_confidence,
        dynamic_range: features.dynamic_range,
        energy: features.energy,
        brightness: features.brightness,
        acousticness: features.acousticness,
        vocal_presence: features.vocal_presence,
        spectral_centroid: features.spectral_centroid,
        spectral_rolloff: features.spectral_rolloff,
        zcr: features.zcr,
        band_shares: features.band_shares,
        ..Default::default()
    };

    let camelot = camelot_code(features.key_index, features.key_is_minor);
    for (i, b) in camelot.bytes().take(3).enumerate() {
        out.camelot[i] = b as c_char;
    }
    Ok(out)
}

/// Camelot wheel mapping (pitch class 0 = C).
fn camelot_code(pitch_class: i32, minor: bool) -> String {
    const MAJOR: [&str; 12] = [
        "8B", "3B", "10B", "5B", "12B", "7B", "2B", "9B", "4B", "11B", "6B", "1B",
    ];
    const MINOR: [&str; 12] = [
        "5A", "12A", "7A", "2A", "9A", "4A", "11A", "6A", "1A", "8A", "3A", "10A",
    ];
    let idx = pitch_class.rem_euclid(12) as usize;
    if minor {
        MINOR[idx].to_string()
    } else {
        MAJOR[idx].to_string()
    }
}

/// Analyse one audio file. Returns NULL only on allocation failure.
///
/// # Safety
/// `path` must be a valid NUL-terminated UTF-8 C string.
#[no_mangle]
pub unsafe extern "C" fn soncore_analyze_track(path: *const c_char) -> *mut SoncoreAnalysis {
    if path.is_null() {
        return Box::into_raw(Box::new(error_result("null path")));
    }

    let path_str = match CStr::from_ptr(path).to_str() {
        Ok(s) => s.to_owned(),
        Err(_) => {
            // Permanent input problem: mark it unsupported so the analyzer
            // records a skip instead of retrying the same file on every boot.
            return Box::into_raw(Box::new(error_result(
                "unsupported: path is not valid UTF-8",
            )));
        }
    };

    let result = catch_unwind(AssertUnwindSafe(|| analyse(&path_str)));
    let boxed = match result {
        Ok(Ok(analysis)) => analysis,
        Ok(Err(message)) => error_result(&message),
        Err(_) => error_result("panic while analysing track"),
    };
    Box::into_raw(Box::new(boxed))
}

/// Free an analysis returned by `soncore_analyze_track`.
///
/// # Safety
/// `ptr` must be NULL or a pointer returned by `soncore_analyze_track`, and
/// must not be freed twice.
#[no_mangle]
pub unsafe extern "C" fn soncore_free_analysis(ptr: *mut SoncoreAnalysis) {
    if ptr.is_null() {
        return;
    }
    let boxed = Box::from_raw(ptr);
    if !boxed.error.is_null() {
        drop(CString::from_raw(boxed.error));
    }
    drop(boxed);
}

// ---------------------------------------------------------------------------
// Embeddings (Milestone 3)
//
// The symbols below exist in every build. Without the `embed` feature they
// report unavailability, so Go can link one staticlib either way.
// ---------------------------------------------------------------------------

/// Width of a CLAP audio embedding.
#[no_mangle]
pub extern "C" fn soncore_embedding_dim() -> i32 {
    #[cfg(feature = "embed")]
    {
        embed::DIM as i32
    }
    #[cfg(not(feature = "embed"))]
    {
        512
    }
}

/// 1 when the binary was compiled with ONNX Runtime support.
#[no_mangle]
pub extern "C" fn soncore_embedding_available() -> i32 {
    #[cfg(feature = "embed")]
    {
        1
    }
    #[cfg(not(feature = "embed"))]
    {
        0
    }
}

/// Writes `msg` into a caller-provided buffer, always NUL-terminated.
unsafe fn write_err(err: *mut c_char, cap: i32, msg: &str) {
    if err.is_null() || cap <= 0 {
        return;
    }
    let bytes = msg.as_bytes();
    let n = bytes.len().min((cap - 1) as usize);
    std::ptr::copy_nonoverlapping(bytes.as_ptr(), err as *mut u8, n);
    *err.add(n) = 0;
}

// The handle is an opaque `*mut c_void` (a boxed `embed::Embedder`), so the
// generated header never has to describe a Rust type.
/// Creates an embedder for `model_path` (a CLAP audio-tower ONNX file).
///
/// Returns NULL on failure and writes a message into `err`.
///
/// # Safety
/// `model_path` must be a NUL-terminated UTF-8 string; `err` may be NULL.
#[no_mangle]
pub unsafe extern "C" fn soncore_embedder_new(
    model_path: *const c_char,
    err: *mut c_char,
    err_cap: i32,
) -> *mut c_void {
    #[cfg(not(feature = "embed"))]
    {
        let _ = model_path;
        write_err(
            err,
            err_cap,
            "embeddings not compiled in (build with --features embed)",
        );
        ptr::null_mut()
    }

    #[cfg(feature = "embed")]
    {
        if model_path.is_null() {
            write_err(err, err_cap, "null model path");
            return ptr::null_mut();
        }
        let path = match CStr::from_ptr(model_path).to_str() {
            Ok(p) => p.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "model path is not valid UTF-8");
                return ptr::null_mut();
            }
        };

        let created = catch_unwind(AssertUnwindSafe(|| embed::Embedder::new(&path)));
        match created {
            Ok(Ok(inner)) => Box::into_raw(Box::new(inner)) as *mut c_void,
            Ok(Err(message)) => {
                write_err(err, err_cap, &message);
                ptr::null_mut()
            }
            Err(_) => {
                write_err(err, err_cap, "panic while loading the embedding model");
                ptr::null_mut()
            }
        }
    }
}

/// Frees an embedder. NULL is a no-op.
///
/// # Safety
/// `e` must come from `soncore_embedder_new` and must not be freed twice.
#[no_mangle]
pub unsafe extern "C" fn soncore_embedder_free(e: *mut c_void) {
    // The guard is not optional: Box::from_raw(NULL) is UB. Clippy's
    // needless_return fix would have removed it because, without the embed
    // feature, nothing follows, so the check is written as a positive branch.
    #[cfg(feature = "embed")]
    {
        if !e.is_null() {
            drop(Box::from_raw(e as *mut embed::Embedder));
        }
    }
    #[cfg(not(feature = "embed"))]
    {
        let _ = e;
    }
}

/// Embeds one audio file into `out` (capacity `out_cap` floats).
///
/// Returns 0 on success, -1 on error, -2 when embeddings are not compiled in.
///
/// # Safety
/// `e` must be a live embedder, `path` a NUL-terminated UTF-8 string, `out`
/// must have room for `soncore_embedding_dim()` floats, `err` may be NULL.
#[no_mangle]
pub unsafe extern "C" fn soncore_embed_track(
    e: *mut c_void,
    path: *const c_char,
    out: *mut f32,
    out_cap: i32,
    err: *mut c_char,
    err_cap: i32,
) -> i32 {
    #[cfg(not(feature = "embed"))]
    {
        let _ = (e, path, out, out_cap);
        write_err(
            err,
            err_cap,
            "embeddings not compiled in (build with --features embed)",
        );
        -2
    }

    #[cfg(feature = "embed")]
    {
        if e.is_null() || path.is_null() || out.is_null() {
            write_err(err, err_cap, "null argument");
            return -1;
        }
        let needed = embed::DIM as i32;
        if out_cap < needed {
            write_err(err, err_cap, "output buffer too small");
            return -1;
        }
        let audio = match CStr::from_ptr(path).to_str() {
            Ok(p) => p.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "audio path is not valid UTF-8");
                return -1;
            }
        };

        let embedder = &mut *(e as *mut embed::Embedder);
        let result = catch_unwind(AssertUnwindSafe(|| embedder.embed_file(&audio)));
        match result {
            Ok(Ok(embedding)) => {
                std::ptr::copy_nonoverlapping(embedding.values.as_ptr(), out, embed::DIM);
                0
            }
            Ok(Err(message)) => {
                write_err(err, err_cap, &message);
                -1
            }
            Err(_) => {
                write_err(err, err_cap, "panic while embedding");
                -1
            }
        }
    }
}

/// Creates a text-only embedder (no audio tower).
///
/// Prompt embedding is interactive and must not queue behind background audio
/// inference, so Go keeps a second handle with its own mutex.
///
/// # Safety
/// Both paths must be NUL-terminated UTF-8; `err` may be NULL.
#[no_mangle]
pub unsafe extern "C" fn soncore_embedder_new_text(
    model_path: *const c_char,
    tokenizer_path: *const c_char,
    err: *mut c_char,
    err_cap: i32,
) -> *mut c_void {
    #[cfg(not(feature = "embed"))]
    {
        let _ = (model_path, tokenizer_path);
        write_err(
            err,
            err_cap,
            "embeddings not compiled in (build with --features embed)",
        );
        ptr::null_mut()
    }

    #[cfg(feature = "embed")]
    {
        if model_path.is_null() || tokenizer_path.is_null() {
            write_err(err, err_cap, "null argument");
            return ptr::null_mut();
        }
        let model = match CStr::from_ptr(model_path).to_str() {
            Ok(v) => v.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "model path is not valid UTF-8");
                return ptr::null_mut();
            }
        };
        let tokenizer = match CStr::from_ptr(tokenizer_path).to_str() {
            Ok(v) => v.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "tokenizer path is not valid UTF-8");
                return ptr::null_mut();
            }
        };

        match catch_unwind(AssertUnwindSafe(|| {
            embed::Embedder::new_text(&model, &tokenizer)
        })) {
            Ok(Ok(embedder)) => Box::into_raw(Box::new(embedder)) as *mut c_void,
            Ok(Err(message)) => {
                write_err(err, err_cap, &message);
                ptr::null_mut()
            }
            Err(_) => {
                write_err(err, err_cap, "panic while loading the text model");
                ptr::null_mut()
            }
        }
    }
}

/// Loads the CLAP text tower + tokenizer for semantic prompt search.
///
/// Returns 0 on success, -1 on error, -2 when embeddings are not compiled in.
///
/// # Safety
/// `e` must be a live embedder; both paths must be NUL-terminated UTF-8.
#[no_mangle]
pub unsafe extern "C" fn soncore_embedder_load_text(
    e: *mut c_void,
    model_path: *const c_char,
    tokenizer_path: *const c_char,
    err: *mut c_char,
    err_cap: i32,
) -> i32 {
    #[cfg(not(feature = "embed"))]
    {
        let _ = (e, model_path, tokenizer_path);
        write_err(
            err,
            err_cap,
            "embeddings not compiled in (build with --features embed)",
        );
        -2
    }

    #[cfg(feature = "embed")]
    {
        if e.is_null() || model_path.is_null() || tokenizer_path.is_null() {
            write_err(err, err_cap, "null argument");
            return -1;
        }
        let model = match CStr::from_ptr(model_path).to_str() {
            Ok(v) => v.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "model path is not valid UTF-8");
                return -1;
            }
        };
        let tokenizer = match CStr::from_ptr(tokenizer_path).to_str() {
            Ok(v) => v.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "tokenizer path is not valid UTF-8");
                return -1;
            }
        };

        let embedder = &mut *(e as *mut embed::Embedder);
        match catch_unwind(AssertUnwindSafe(|| embedder.load_text(&model, &tokenizer))) {
            Ok(Ok(())) => 0,
            Ok(Err(message)) => {
                write_err(err, err_cap, &message);
                -1
            }
            Err(_) => {
                write_err(err, err_cap, "panic while loading the text model");
                -1
            }
        }
    }
}

/// Embeds a prompt into the CLAP shared space.
///
/// Returns 0 on success, -1 on error, -2 when unavailable.
///
/// # Safety
/// `e` must be a live embedder, `text` a NUL-terminated UTF-8 string, `out`
/// must have room for `soncore_embedding_dim()` floats.
#[no_mangle]
pub unsafe extern "C" fn soncore_embed_text(
    e: *mut c_void,
    text: *const c_char,
    out: *mut f32,
    out_cap: i32,
    err: *mut c_char,
    err_cap: i32,
) -> i32 {
    #[cfg(not(feature = "embed"))]
    {
        let _ = (e, text, out, out_cap);
        write_err(
            err,
            err_cap,
            "embeddings not compiled in (build with --features embed)",
        );
        -2
    }

    #[cfg(feature = "embed")]
    {
        if e.is_null() || text.is_null() || out.is_null() {
            write_err(err, err_cap, "null argument");
            return -1;
        }
        if out_cap < embed::DIM as i32 {
            write_err(err, err_cap, "output buffer too small");
            return -1;
        }
        let prompt = match CStr::from_ptr(text).to_str() {
            Ok(v) => v.to_owned(),
            Err(_) => {
                write_err(err, err_cap, "prompt is not valid UTF-8");
                return -1;
            }
        };

        let embedder = &mut *(e as *mut embed::Embedder);
        match catch_unwind(AssertUnwindSafe(|| embedder.embed_text(&prompt))) {
            Ok(Ok(values)) => {
                std::ptr::copy_nonoverlapping(values.as_ptr(), out, embed::DIM);
                0
            }
            Ok(Err(message)) => {
                write_err(err, err_cap, &message);
                -1
            }
            Err(_) => {
                write_err(err, err_cap, "panic while embedding the prompt");
                -1
            }
        }
    }
}

/// Returns a static version string ("0.1.0"). Do not free.
#[no_mangle]
pub extern "C" fn soncore_dsp_version() -> *const c_char {
    static VERSION: &[u8] = b"0.1.0\0";
    VERSION.as_ptr() as *const c_char
}

#[cfg(test)]
mod tests {
    use super::camelot_code;

    #[test]
    fn camelot_wheel_is_correct() {
        assert_eq!(camelot_code(0, false), "8B"); // C major
        assert_eq!(camelot_code(9, false), "11B"); // A major
        assert_eq!(camelot_code(11, false), "1B"); // B major
        assert_eq!(camelot_code(9, true), "8A"); // A minor
        assert_eq!(camelot_code(1, true), "12A"); // C# minor
        assert_eq!(camelot_code(8, true), "1A"); // G# minor
    }

    #[test]
    fn negative_pitch_classes_wrap() {
        assert_eq!(camelot_code(-3, false), "11B"); // -3 -> pitch class 9 (A)
    }
}
