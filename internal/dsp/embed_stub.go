//go:build !soncore_dsp || !cgo

package dsp

// EmbeddingCompiled reports whether the linked staticlib was built with ONNX
// Runtime support. False for stub builds.
func EmbeddingCompiled() bool { return false }

// NewEmbedder always fails in a stub build.
func NewEmbedder(modelPath string) (*Embedder, error) {
	return nil, ErrEmbeddingUnavailable
}

// Embed always fails in a stub build.
func (e *Embedder) Embed(path string) ([]float32, error) {
	return nil, ErrEmbeddingUnavailable
}

// Close is a no-op in a stub build.
func (e *Embedder) Close() {}

// LoadText always fails in a stub build.
func (e *Embedder) LoadText(modelPath, tokenizerPath string) error {
	return ErrEmbeddingUnavailable
}

// EmbedText always fails in a stub build.
func (e *Embedder) EmbedText(text string) ([]float32, error) {
	return nil, ErrEmbeddingUnavailable
}

// NewTextEmbedder always fails in a stub build.
func NewTextEmbedder(modelPath, tokenizerPath string) (*Embedder, error) {
	return nil, ErrEmbeddingUnavailable
}
