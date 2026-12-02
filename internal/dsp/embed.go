package dsp

import (
	"errors"
	"unsafe"
)

// EmbeddingDim is the width of a CLAP audio embedding.
const EmbeddingDim = 512

// ErrEmbeddingUnavailable means this binary cannot produce embeddings: either
// it was built without the Rust `embed` feature, or no model is configured.
var ErrEmbeddingUnavailable = errors.New("dsp: embeddings unavailable (rebuild with the embed feature and set SONCORE_EMBED_MODEL)")

// Embedder is an opaque handle to one ONNX Runtime session.
//
// It is NOT safe for concurrent use: the underlying session is mutable, so the
// caller must serialize calls (the analyzer guards it with a mutex).
type Embedder struct {
	handle unsafe.Pointer
	model  string
}

// Model returns the ONNX model path this embedder loaded.
func (e *Embedder) Model() string {
	if e == nil {
		return ""
	}
	return e.model
}
