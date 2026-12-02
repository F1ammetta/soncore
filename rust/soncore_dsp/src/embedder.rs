//! Placeholder for Milestone 3 (CLAP / MERT embeddings via ONNX Runtime).
//!
//! Kept as its own module so the FFI surface does not have to change when the
//! embedder lands: `soncore_embed_track` will live next to `analyse`.

#![allow(dead_code)]

/// Whether this build can produce embeddings. Always false in M2.
pub fn available() -> bool {
    false
}

/// Placeholder embedding dimension (CLAP audio tower = 512).
pub const EMBEDDING_DIM: usize = 512;
