//! Real-model embedding check. Skipped unless the environment points at a
//! CLAP audio-tower ONNX file and at least three audio files:
//!
//!   SONCORE_EMBED_MODEL=/path/clap_audio.onnx \
//!   SONCORE_EMBED_FILES=/a.flac,/b.flac,/c.flac \
//!   cargo test --features embed --test embed_real -- --nocapture
//!
//! The first two files should be from the same album/artist and the third from
//! a different style, so the assertion is meaningful.
#![cfg(feature = "embed")]

use soncore_dsp::embed::Embedder;

fn cos(a: &[f32], b: &[f32]) -> f32 {
    a.iter().zip(b).map(|(x, y)| x * y).sum()
}

#[test]
fn clap_embeddings_on_real_audio() {
    let model = match std::env::var("SONCORE_EMBED_MODEL") {
        Ok(v) if !v.is_empty() => v,
        _ => {
            eprintln!("skip: SONCORE_EMBED_MODEL not set");
            return;
        }
    };
    let files: Vec<String> = std::env::var("SONCORE_EMBED_FILES")
        .unwrap_or_default()
        .split(',')
        .filter(|s| !s.is_empty())
        .map(str::to_string)
        .collect();
    if files.len() < 3 {
        eprintln!("skip: need three files in SONCORE_EMBED_FILES");
        return;
    }

    let mut embedder = Embedder::new(&model).expect("load model");

    let a = embedder.embed_file(&files[0]).expect("embed a");
    let a2 = embedder.embed_file(&files[0]).expect("embed a again");
    let b = embedder.embed_file(&files[1]).expect("embed b");
    let c = embedder.embed_file(&files[2]).expect("embed c");

    assert_eq!(a.values.len(), 512, "embedding width");
    assert!(a.windows >= 1);

    let norm: f32 = a.values.iter().map(|v| v * v).sum::<f32>().sqrt();
    assert!((norm - 1.0).abs() < 1e-3, "not unit length: {norm}");

    let repeat = cos(&a.values, &a2.values);
    let same_album = cos(&a.values, &b.values);
    let cross_genre = cos(&a.values, &c.values);

    println!(
        "windows={} repeat={repeat:.4} same-album={same_album:.4} cross-genre={cross_genre:.4}",
        a.windows
    );
    for (i, v) in a.values.iter().enumerate().take(5) {
        println!("  d{i} = {v:.4}");
    }

    assert!(repeat > 0.999, "same file is not stable: {repeat}");
    assert!(
        same_album > cross_genre,
        "same album ({same_album}) should beat cross genre ({cross_genre})"
    );
}
