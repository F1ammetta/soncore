//go:build soncore_dsp && cgo

package dsp

/*
#cgo CFLAGS: -I${SRCDIR}/../../rust/soncore_dsp/include
#cgo LDFLAGS: -L${SRCDIR}/../../rust/soncore_dsp/target/release -lsoncore_dsp -lstdc++ -lm -ldl -lpthread
#include <stdlib.h>
#include "soncore_dsp.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"
)

// Available reports whether the real compute plane is linked.
func Available() bool { return true }

func version() string {
	return C.GoString(C.soncore_dsp_version())
}

// Analyze runs one synchronous analysis pass over the file at path.
//
// The Rust side returns a heap allocation that is always freed here with
// `soncore_free_analysis`, including on the error path.
func Analyze(path string) (Features, error) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	res := C.soncore_analyze_track(cPath)
	if res == nil {
		return Features{}, fmt.Errorf("dsp: analyzing %s: allocation failure", path)
	}
	defer C.soncore_free_analysis(res)

	if res.ok == 0 {
		msg := "unknown error"
		if res.error != nil {
			msg = C.GoString(res.error)
		}
		// Rust prefixes undecodable containers/codecs with "unsupported:" so
		// the analyzer can mark them as skipped instead of retrying.
		if strings.HasPrefix(msg, "unsupported:") {
			return Features{}, fmt.Errorf("%w: %s: %s", ErrUnsupported, path, msg)
		}
		return Features{}, errors.New("dsp: analyzing " + path + ": " + msg)
	}

	var camelot []byte
	for _, c := range res.camelot {
		if c == 0 {
			break
		}
		camelot = append(camelot, byte(c))
	}

	var bands [dspBandCount]float32
	for i := range bands {
		bands[i] = float32(res.band_shares[i])
	}

	return Features{
		DurationMS:       int64(res.duration_ms),
		SampleRate:       uint32(res.sample_rate),
		Channels:         uint32(res.channels),
		BPM:              float32(res.bpm),
		BPMConfidence:    float32(res.bpm_confidence),
		KeyIndex:         int(res.key_index),
		KeyIsMinor:       res.key_is_minor != 0,
		KeyConfidence:    float32(res.key_confidence),
		Camelot:          string(camelot),
		LUFS:             float32(res.lufs_integrated),
		DynamicRange:     float32(res.dynamic_range),
		Energy:           float32(res.energy),
		Brightness:       float32(res.brightness),
		Acousticness:     float32(res.acousticness),
		VocalPresence:    float32(res.vocal_presence),
		SpectralCentroid: float32(res.spectral_centroid),
		SpectralRolloff:  float32(res.spectral_rolloff),
		ZCR:              float32(res.zcr),
		Peak:             float32(res.peak),
		BandShares:       bands,
	}, nil
}
