//go:build soncore_dsp && cgo

package dsp

/*
#include <stdlib.h>
#include "soncore_dsp.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// errCap is the size of the C error buffer. Messages are short; this only has
// to be big enough to be useful in a log line.
const errCap = 512

// EmbeddingCompiled reports whether the linked staticlib was built with ONNX
// Runtime support.
func EmbeddingCompiled() bool {
	return C.soncore_embedding_available() != 0
}

// NewEmbedder loads an ONNX model and returns a handle. The caller owns it and
// must call Close.
func NewEmbedder(modelPath string) (*Embedder, error) {
	cPath := C.CString(modelPath)
	defer C.free(unsafe.Pointer(cPath))

	errBuf := C.malloc(errCap)
	defer C.free(errBuf)
	*(*byte)(errBuf) = 0

	h := C.soncore_embedder_new(cPath, (*C.char)(errBuf), C.int(errCap))
	if h == nil {
		return nil, fmt.Errorf("dsp: load embedding model %s: %s", modelPath, C.GoString((*C.char)(errBuf)))
	}
	return &Embedder{handle: unsafe.Pointer(h), model: modelPath}, nil
}

// NewTextEmbedder loads only the CLAP text tower. It is a separate handle so
// prompt embedding never waits behind background audio inference.
func NewTextEmbedder(modelPath, tokenizerPath string) (*Embedder, error) {
	cModel := C.CString(modelPath)
	defer C.free(unsafe.Pointer(cModel))
	cTok := C.CString(tokenizerPath)
	defer C.free(unsafe.Pointer(cTok))

	errBuf := C.malloc(errCap)
	defer C.free(errBuf)
	*(*byte)(errBuf) = 0

	h := C.soncore_embedder_new_text(cModel, cTok, (*C.char)(errBuf), C.int(errCap))
	if h == nil {
		return nil, fmt.Errorf("dsp: load text model %s: %s", modelPath, C.GoString((*C.char)(errBuf)))
	}
	return &Embedder{handle: unsafe.Pointer(h), model: modelPath}, nil
}

// LoadText loads the CLAP text tower and tokenizer, enabling semantic prompt
// search. Optional: without it the server falls back to metadata retrieval.
func (e *Embedder) LoadText(modelPath, tokenizerPath string) error {
	if e == nil || e.handle == nil {
		return ErrEmbeddingUnavailable
	}
	cModel := C.CString(modelPath)
	defer C.free(unsafe.Pointer(cModel))
	cTok := C.CString(tokenizerPath)
	defer C.free(unsafe.Pointer(cTok))

	errBuf := C.malloc(errCap)
	defer C.free(errBuf)
	*(*byte)(errBuf) = 0

	rc := C.soncore_embedder_load_text(e.handle, cModel, cTok, (*C.char)(errBuf), C.int(errCap))
	switch rc {
	case 0:
		return nil
	case -2:
		return ErrEmbeddingUnavailable
	default:
		return fmt.Errorf("dsp: load text model %s: %s", modelPath, C.GoString((*C.char)(errBuf)))
	}
}

// EmbedText embeds a prompt into the CLAP shared space.
func (e *Embedder) EmbedText(text string) ([]float32, error) {
	if e == nil || e.handle == nil {
		return nil, ErrEmbeddingUnavailable
	}
	out := make([]float32, EmbeddingDim)
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))

	errBuf := C.malloc(errCap)
	defer C.free(errBuf)
	*(*byte)(errBuf) = 0

	rc := C.soncore_embed_text(e.handle, cText,
		(*C.float)(unsafe.Pointer(&out[0])), C.int(EmbeddingDim),
		(*C.char)(errBuf), C.int(errCap))
	switch rc {
	case 0:
		return out, nil
	case -2:
		return nil, ErrEmbeddingUnavailable
	default:
		return nil, fmt.Errorf("dsp: embed prompt: %s", C.GoString((*C.char)(errBuf)))
	}
}

// Embed computes the embedding for one audio file. The returned slice has
// EmbeddingDim elements and unit length.
func (e *Embedder) Embed(path string) ([]float32, error) {
	if e == nil || e.handle == nil {
		return nil, ErrEmbeddingUnavailable
	}

	out := make([]float32, EmbeddingDim)
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	errBuf := C.malloc(errCap)
	defer C.free(errBuf)
	*(*byte)(errBuf) = 0

	rc := C.soncore_embed_track(
		e.handle,
		cPath,
		(*C.float)(unsafe.Pointer(&out[0])),
		C.int(EmbeddingDim),
		(*C.char)(errBuf),
		C.int(errCap),
	)
	switch rc {
	case 0:
		return out, nil
	case -2:
		return nil, ErrEmbeddingUnavailable
	default:
		return nil, fmt.Errorf("dsp: embed %s: %s", path, C.GoString((*C.char)(errBuf)))
	}
}

// Close frees the underlying ONNX Runtime session.
func (e *Embedder) Close() {
	if e == nil || e.handle == nil {
		return
	}
	C.soncore_embedder_free(e.handle)
	e.handle = nil
}
